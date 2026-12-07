// Package render turns the files of an application's source into Nomad jobs.
//
// HCL job files are parsed by the Nomad cluster itself (through the
// /v1/jobs/parse endpoint), so the result is exactly what `nomad job run`
// would submit, with the parser version of the target cluster.
package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/hashicorp/nomad/api"
	"github.com/zclconf/go-cty/cty"

	"github.com/CaravanOss/caravan/internal/config"
)

// Hook names a sync phase in which a batch job is run.
type Hook string

// Supported hooks.
const (
	HookNone     Hook = ""
	HookPreSync  Hook = "PreSync"
	HookPostSync Hook = "PostSync"
	HookSyncFail Hook = "SyncFail"
)

// HookDeletePolicy controls when a hook job is purged.
type HookDeletePolicy string

// Supported hook delete policies.
const (
	// BeforeHookCreation purges the previous run right before running the
	// hook again. It is the default.
	BeforeHookCreation HookDeletePolicy = "BeforeHookCreation"
	// HookSucceeded purges the hook job as soon as it completes successfully.
	HookSucceeded HookDeletePolicy = "HookSucceeded"
)

// Resource is a rendered Nomad job and the Caravan annotations of its file.
type Resource struct {
	// File is the repository path the job was rendered from.
	File string
	Job  *api.Job
	// Source and Variables are kept so they can be stored as the job's
	// submission in Nomad (visible in the Nomad UI).
	Source    string
	Format    string
	Variables string

	Wave             int
	Hook             Hook
	HookDeletePolicy HookDeletePolicy
	// Prune is false when the file asks Caravan never to delete the job.
	Prune bool
}

// ID returns the job ID.
func (r Resource) ID() string { return *r.Job.ID }

// Namespace returns the job namespace.
func (r Resource) Namespace() string { return *r.Job.Namespace }

// Source gives read access to the files of one commit.
type Source interface {
	ListFiles(ctx context.Context, dir string) ([]string, error)
	ReadFile(ctx context.Context, path string) ([]byte, error)
}

// Parser converts an HCL job specification to a job.
type Parser interface {
	ParseJob(ctx context.Context, hcl, variables string) (*api.Job, error)
}

// FileError reports a problem with a specific file.
type FileError struct {
	File string
	Err  error
}

func (e *FileError) Error() string { return e.File + ": " + e.Err.Error() }
func (e *FileError) Unwrap() error { return e.Err }

// Render renders every job file of an application.
func Render(ctx context.Context, src Source, parser Parser, app config.Application) ([]Resource, error) {
	files, err := src.ListFiles(ctx, app.Source.Path)
	if err != nil {
		return nil, err
	}

	vars, err := loadVariables(ctx, src, app.Source)
	if err != nil {
		return nil, err
	}

	var (
		out  []Resource
		errs []error
		ids  = map[string]string{}
	)
	for _, f := range files {
		if !matches(path.Base(f), app.Source.Include) || isVarFile(f, app.Source.VarFiles) {
			continue
		}
		res, err := renderFile(ctx, src, parser, app, f, vars)
		if err != nil {
			errs = append(errs, &FileError{File: f, Err: err})
			continue
		}
		if other, dup := ids[res.ID()]; dup {
			errs = append(errs, &FileError{File: f, Err: fmt.Errorf("job %q is also defined in %s", res.ID(), other)})
			continue
		}
		ids[res.ID()] = f
		out = append(out, res)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Wave != out[j].Wave {
			return out[i].Wave < out[j].Wave
		}
		return out[i].ID() < out[j].ID()
	})
	return out, nil
}

func renderFile(ctx context.Context, src Source, parser Parser, app config.Application, file string, vars map[string]cty.Value) (Resource, error) {
	content, err := src.ReadFile(ctx, file)
	if err != nil {
		return Resource{}, err
	}
	res := Resource{File: file, Source: string(content), Prune: true, HookDeletePolicy: BeforeHookCreation}

	var job *api.Job
	if strings.HasSuffix(file, ".json") {
		res.Format = "json"
		if job, err = decodeJSONJob(content); err != nil {
			return Resource{}, err
		}
	} else {
		res.Format = "hcl2"
		if err := parseAnnotations(string(content), &res); err != nil {
			return Resource{}, err
		}
		declared, err := declaredVariables(file, content)
		if err != nil {
			return Resource{}, err
		}
		res.Variables = formatVariables(vars, declared)
		if job, err = parser.ParseJob(ctx, string(content), res.Variables); err != nil {
			return Resource{}, err
		}
	}
	if job == nil || job.ID == nil || *job.ID == "" {
		return Resource{}, errors.New("the job has no ID")
	}

	// Pin the destination namespace and region.
	ns := app.Destination.Namespace
	if job.Namespace != nil && *job.Namespace != "" && *job.Namespace != "default" && *job.Namespace != ns {
		return Resource{}, fmt.Errorf("job %q declares namespace %q but the application deploys to %q", *job.ID, *job.Namespace, ns)
	}
	job.Namespace = &ns
	if r := app.Destination.Region; r != "" {
		job.Region = &r
	}

	if res.Hook != HookNone {
		if job.Type == nil || (*job.Type != "batch" && *job.Type != "sysbatch") {
			return Resource{}, fmt.Errorf("hook job %q must be of type batch", *job.ID)
		}
		if job.IsPeriodic() || job.IsParameterized() {
			return Resource{}, fmt.Errorf("hook job %q cannot be periodic or parameterized", *job.ID)
		}
	}
	res.Job = job
	return res, nil
}

func decodeJSONJob(content []byte) (*api.Job, error) {
	// Accept both {"Job": {...}} (the API format) and a bare job object.
	var wrapped struct {
		Job *api.Job `json:"Job"`
	}
	if err := json.Unmarshal(content, &wrapped); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	job := wrapped.Job
	if job == nil {
		job = &api.Job{}
		if err := json.Unmarshal(content, job); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
	}
	job.Canonicalize()
	return job, nil
}

var annotationRe = regexp.MustCompile(`^\s*(?:#|//)\s*caravan:([a-z-]+)\s*=\s*(.*?)\s*$`)

// parseAnnotations reads "# caravan:key = value" comments from the header of a
// job file (the comment lines before the first non-comment line).
func parseAnnotations(content string, res *Resource) error {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "//") {
			break
		}
		m := annotationRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		key, value := m[1], strings.Trim(m[2], `"`)
		switch key {
		case "sync-wave":
			w, err := strconv.Atoi(value)
			if err != nil {
				return fmt.Errorf("caravan:sync-wave must be an integer, got %q", value)
			}
			res.Wave = w
		case "hook":
			switch h := Hook(value); h {
			case HookPreSync, HookPostSync, HookSyncFail:
				res.Hook = h
			default:
				return fmt.Errorf("caravan:hook must be PreSync, PostSync or SyncFail, got %q", value)
			}
		case "hook-delete-policy":
			switch p := HookDeletePolicy(value); p {
			case BeforeHookCreation, HookSucceeded:
				res.HookDeletePolicy = p
			default:
				return fmt.Errorf("caravan:hook-delete-policy must be BeforeHookCreation or HookSucceeded, got %q", value)
			}
		case "prune":
			b, err := strconv.ParseBool(value)
			if err != nil {
				return fmt.Errorf("caravan:prune must be true or false, got %q", value)
			}
			res.Prune = b
		default:
			return fmt.Errorf("unknown annotation caravan:%s", key)
		}
	}
	return nil
}

// loadVariables merges the variable files of a source and its inline vars.
// Later files override earlier ones; inline vars override every file.
func loadVariables(ctx context.Context, src Source, s config.Source) (map[string]cty.Value, error) {
	vars := map[string]cty.Value{}
	for _, f := range s.VarFiles {
		content, err := src.ReadFile(ctx, f)
		if err != nil {
			return nil, err
		}
		file, diags := hclsyntax.ParseConfig(content, f, hcl.InitialPos)
		if diags.HasErrors() {
			return nil, &FileError{File: f, Err: diags}
		}
		attrs, diags := file.Body.JustAttributes()
		if diags.HasErrors() {
			return nil, &FileError{File: f, Err: diags}
		}
		for name, attr := range attrs {
			v, diags := attr.Expr.Value(nil)
			if diags.HasErrors() {
				return nil, &FileError{File: f, Err: diags}
			}
			vars[name] = v
		}
	}
	for k, v := range s.Vars {
		vars[k] = v
	}
	return vars, nil
}

// declaredVariables returns the names of the variable blocks of a job file.
// Only declared variables are passed to the parser so a shared variable file
// can serve several jobs.
func declaredVariables(file string, content []byte) (map[string]bool, error) {
	f, diags := hclsyntax.ParseConfig(content, file, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, diags
	}
	body, ok := f.Body.(*hclsyntax.Body)
	if !ok {
		return nil, nil
	}
	names := map[string]bool{}
	for _, b := range body.Blocks {
		if b.Type == "variable" && len(b.Labels) == 1 {
			names[b.Labels[0]] = true
		}
	}
	return names, nil
}

// formatVariables writes variable values as the content of an HCL
// variables file, keeping only the declared ones.
func formatVariables(vars map[string]cty.Value, declared map[string]bool) string {
	names := make([]string, 0, len(vars))
	for k := range vars {
		if declared[k] {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	f := hclwrite.NewEmptyFile()
	for _, k := range names {
		f.Body().SetAttributeValue(k, vars[k])
	}
	return string(f.Bytes())
}

func matches(name string, patterns []string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, name); ok {
			return true
		}
	}
	return false
}

func isVarFile(file string, varFiles []string) bool {
	for _, v := range varFiles {
		if v == file {
			return true
		}
	}
	return false
}
