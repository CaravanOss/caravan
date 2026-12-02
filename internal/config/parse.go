package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
)

type fileConfig struct {
	Agent         *agentBlock         `hcl:"agent,block"`
	Clusters      []clusterBlock      `hcl:"cluster,block"`
	Repositories  []repositoryBlock   `hcl:"repository,block"`
	Applications  []applicationBlock  `hcl:"application,block"`
	Notifications []notificationBlock `hcl:"notification,block"`
}

type agentBlock struct {
	Listen         *string `hcl:"listen,optional"`
	DataDir        *string `hcl:"data_dir,optional"`
	PollInterval   *string `hcl:"poll_interval,optional"`
	APIToken       *string `hcl:"api_token,optional"`
	WebhookSecret  *string `hcl:"webhook_secret,optional"`
	StateNamespace *string `hcl:"state_namespace,optional"`
	UI             *bool   `hcl:"ui,optional"`
	ExternalURL    *string `hcl:"external_url,optional"`
	MetricsToken   *string `hcl:"metrics_token,optional"`
	Console        *bool   `hcl:"console,optional"`
}

type clusterBlock struct {
	Name          string  `hcl:"name,label"`
	Address       *string `hcl:"address,optional"`
	Token         *string `hcl:"token,optional"`
	Region        *string `hcl:"region,optional"`
	CACert        *string `hcl:"ca_cert,optional"`
	TLSServerName *string `hcl:"tls_server_name,optional"`
	TLSSkipVerify *bool   `hcl:"tls_skip_verify,optional"`
}

type repositoryBlock struct {
	Name         string             `hcl:"name,label"`
	URL          string             `hcl:"url"`
	Username     *string            `hcl:"username,optional"`
	Password     *string            `hcl:"password,optional"`
	SSHKeyFile   *string            `hcl:"ssh_key_file,optional"`
	CommitStatus *commitStatusBlock `hcl:"commit_status,block"`
}

type commitStatusBlock struct {
	Provider   *string `hcl:"provider,optional"`
	Token      *string `hcl:"token,optional"`
	APIURL     *string `hcl:"api_url,optional"`
	Repository *string `hcl:"repository,optional"`
}

type notificationBlock struct {
	Name         string   `hcl:"name,label"`
	Type         string   `hcl:"type"`
	URL          string   `hcl:"url"`
	Secret       *string  `hcl:"secret,optional"`
	Events       []string `hcl:"events,optional"`
	Applications []string `hcl:"applications,optional"`
}

type applicationBlock struct {
	Name              string            `hcl:"name,label"`
	Project           *string           `hcl:"project,optional"`
	Source            sourceBlock       `hcl:"source,block"`
	Destination       *destinationBlock `hcl:"destination,block"`
	SyncPolicy        *syncPolicyBlock  `hcl:"sync_policy,block"`
	IgnoreDifferences []ignoreBlock     `hcl:"ignore_differences,block"`
}

type sourceBlock struct {
	Repo     string    `hcl:"repo"`
	Revision *string   `hcl:"revision,optional"`
	Path     *string   `hcl:"path,optional"`
	Include  []string  `hcl:"include,optional"`
	VarFiles []string  `hcl:"var_files,optional"`
	Vars     cty.Value `hcl:"vars,optional"`
}

type destinationBlock struct {
	Cluster   *string `hcl:"cluster,optional"`
	Namespace *string `hcl:"namespace,optional"`
	Region    *string `hcl:"region,optional"`
}

type syncPolicyBlock struct {
	Automated       *automatedBlock `hcl:"automated,block"`
	Retry           *retryBlock     `hcl:"retry,block"`
	CreateNamespace *bool           `hcl:"create_namespace,optional"`
	PrunePurge      *bool           `hcl:"prune_purge,optional"`
	AdoptExisting   *bool           `hcl:"adopt_existing,optional"`
	MaxPrune        *int            `hcl:"max_prune,optional"`
	HealthTimeout   *string         `hcl:"health_timeout,optional"`
}

type automatedBlock struct {
	Prune    *bool `hcl:"prune,optional"`
	SelfHeal *bool `hcl:"self_heal,optional"`
}

type retryBlock struct {
	Limit   *int     `hcl:"limit,optional"`
	Backoff *string  `hcl:"backoff,optional"`
	Factor  *float64 `hcl:"factor,optional"`
	Max     *string  `hcl:"max,optional"`
}

type ignoreBlock struct {
	Job   *string  `hcl:"job,optional"`
	Paths []string `hcl:"paths"`
}

var (
	nameRe       = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	identifierRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
)

// envFunc implements env("NAME") so secrets can be read from the environment
// instead of being written in the configuration file.
var envFunc = function.New(&function.Spec{
	Params: []function.Parameter{{Name: "name", Type: cty.String}},
	Type:   function.StaticReturnType(cty.String),
	Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
		return cty.StringVal(os.Getenv(args[0].AsString())), nil
	},
})

// Parse decodes and validates configuration source. The filename is only
// used in error messages.
func Parse(filename string, src []byte) (*Config, error) {
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, diags
	}
	ctx := &hcl.EvalContext{Functions: map[string]function.Function{"env": envFunc}}

	var raw fileConfig
	if diags := gohcl.DecodeBody(file.Body, ctx, &raw); diags.HasErrors() {
		return nil, diags
	}
	cfg, err := build(&raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	return cfg, nil
}

func build(raw *fileConfig) (*Config, error) {
	var errs []error
	cfg := &Config{}

	// Agent.
	a := raw.Agent
	if a == nil {
		a = &agentBlock{}
	}
	cfg.Agent = Agent{
		Listen:         strOr(a.Listen, DefaultListen),
		DataDir:        strOr(a.DataDir, DefaultDataDir),
		APIToken:       strOr(a.APIToken, ""),
		WebhookSecret:  strOr(a.WebhookSecret, ""),
		StateNamespace: strOr(a.StateNamespace, DefaultStateNamespace),
		UI:             boolOr(a.UI, true),
		ExternalURL:    strings.TrimRight(strOr(a.ExternalURL, ""), "/"),
		MetricsToken:   strOr(a.MetricsToken, ""),
		Console:        boolOr(a.Console, false),
	}
	if u := cfg.Agent.ExternalURL; u != "" {
		if pu, err := url.Parse(u); err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" {
			errs = append(errs, fmt.Errorf("agent.external_url %q must be an http or https URL", u))
		}
	}
	var err error
	if cfg.Agent.PollInterval, err = durationOr(a.PollInterval, DefaultPollInterval); err != nil {
		errs = append(errs, fmt.Errorf("agent.poll_interval: %w", err))
	} else if cfg.Agent.PollInterval < 10*time.Second {
		errs = append(errs, errors.New("agent.poll_interval must be at least 10s"))
	}

	// Cluster. The agent manages exactly one cluster.
	switch len(raw.Clusters) {
	case 0:
		cfg.Cluster = Cluster{Name: DefaultClusterName}
	case 1:
		c := raw.Clusters[0]
		cfg.Cluster = Cluster{
			Name:          c.Name,
			Address:       strOr(c.Address, ""),
			Token:         strOr(c.Token, ""),
			Region:        strOr(c.Region, ""),
			CACert:        strOr(c.CACert, ""),
			TLSServerName: strOr(c.TLSServerName, ""),
			TLSSkipVerify: boolOr(c.TLSSkipVerify, false),
		}
		if !nameRe.MatchString(c.Name) {
			errs = append(errs, fmt.Errorf("cluster %q: name must be lowercase letters, digits and dashes", c.Name))
		}
	default:
		errs = append(errs, errors.New("only one cluster block is supported per agent"))
	}

	// Repositories.
	seenRepo := map[string]bool{}
	for _, r := range raw.Repositories {
		if seenRepo[r.Name] {
			errs = append(errs, fmt.Errorf("repository %q is declared twice", r.Name))
		}
		seenRepo[r.Name] = true
		if err := validateRepoURL(r.URL); err != nil {
			errs = append(errs, fmt.Errorf("repository %q: %w", r.Name, err))
		}
		repo := Repository{
			Name:       r.Name,
			URL:        r.URL,
			Username:   strOr(r.Username, ""),
			Password:   strOr(r.Password, ""),
			SSHKeyFile: strOr(r.SSHKeyFile, ""),
		}
		if r.CommitStatus != nil {
			cs, err := buildCommitStatus(r.URL, r.CommitStatus)
			if err != nil {
				errs = append(errs, fmt.Errorf("repository %q: commit_status: %w", r.Name, err))
			}
			repo.CommitStatus = cs
		}
		cfg.Repositories = append(cfg.Repositories, repo)
	}

	// Notifications.
	seenNotif := map[string]bool{}
	for _, nb := range raw.Notifications {
		n, nerrs := buildNotification(nb)
		if seenNotif[nb.Name] {
			nerrs = append(nerrs, errors.New("is declared twice"))
		}
		seenNotif[nb.Name] = true
		for _, e := range nerrs {
			errs = append(errs, fmt.Errorf("notification %q: %w", nb.Name, e))
		}
		cfg.Notifications = append(cfg.Notifications, n)
	}

	// Applications.
	seenApp := map[string]bool{}
	for _, ab := range raw.Applications {
		app, appErrs := buildApplication(ab, cfg.Cluster.Name)
		if seenApp[ab.Name] {
			appErrs = append(appErrs, errors.New("is declared twice"))
		}
		seenApp[ab.Name] = true
		for _, e := range appErrs {
			errs = append(errs, fmt.Errorf("application %q: %w", ab.Name, e))
		}
		cfg.Applications = append(cfg.Applications, app)
	}

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cfg, nil
}

func buildApplication(ab applicationBlock, clusterName string) (Application, []error) {
	var errs []error
	if !nameRe.MatchString(ab.Name) || len(ab.Name) > 63 {
		errs = append(errs, errors.New("name must be 1-63 lowercase letters, digits and dashes"))
	}

	app := Application{
		Name:    ab.Name,
		Project: strOr(ab.Project, "default"),
	}

	// Source.
	src := ab.Source
	app.Source = Source{
		Repo:     src.Repo,
		Revision: strOr(src.Revision, DefaultRevision),
		Path:     strOr(src.Path, "."),
		Include:  src.Include,
		VarFiles: src.VarFiles,
	}
	if len(app.Source.Include) == 0 {
		app.Source.Include = DefaultInclude
	}
	if err := validateRepoURL(src.Repo); err != nil {
		errs = append(errs, fmt.Errorf("source.repo: %w", err))
	}
	if strings.HasPrefix(app.Source.Revision, "-") || strings.ContainsAny(app.Source.Revision, " \t\n") {
		errs = append(errs, errors.New("source.revision is not a valid Git revision"))
	}
	if p, err := cleanRelPath(app.Source.Path); err != nil {
		errs = append(errs, fmt.Errorf("source.path: %w", err))
	} else {
		app.Source.Path = p
	}
	for i, vf := range app.Source.VarFiles {
		p, err := cleanRelPath(path.Join(app.Source.Path, vf))
		if err != nil {
			errs = append(errs, fmt.Errorf("source.var_files[%d]: %w", i, err))
			continue
		}
		app.Source.VarFiles[i] = p
	}
	for _, pattern := range app.Source.Include {
		if _, err := path.Match(pattern, ""); err != nil {
			errs = append(errs, fmt.Errorf("source.include: invalid pattern %q", pattern))
		}
	}
	if !src.Vars.IsNull() {
		t := src.Vars.Type()
		if !t.IsObjectType() && !t.IsMapType() {
			errs = append(errs, errors.New("source.vars must be an object"))
		} else {
			app.Source.Vars = map[string]cty.Value{}
			for k, v := range src.Vars.AsValueMap() {
				if !identifierRe.MatchString(k) {
					errs = append(errs, fmt.Errorf("source.vars: %q is not a valid variable name", k))
				}
				app.Source.Vars[k] = v
			}
		}
	}

	// Destination.
	d := ab.Destination
	if d == nil {
		d = &destinationBlock{}
	}
	app.Destination = Destination{
		Cluster:   strOr(d.Cluster, clusterName),
		Namespace: strOr(d.Namespace, "default"),
		Region:    strOr(d.Region, ""),
	}
	if app.Destination.Cluster != clusterName {
		errs = append(errs, fmt.Errorf("destination.cluster %q is not managed by this agent (expected %q)", app.Destination.Cluster, clusterName))
	}

	// Sync policy.
	sp := ab.SyncPolicy
	if sp == nil {
		sp = &syncPolicyBlock{}
	}
	app.SyncPolicy = SyncPolicy{
		CreateNamespace: boolOr(sp.CreateNamespace, false),
		PrunePurge:      boolOr(sp.PrunePurge, false),
		AdoptExisting:   boolOr(sp.AdoptExisting, false),
		MaxPrune:        intOr(sp.MaxPrune, 0),
	}
	if app.SyncPolicy.MaxPrune < 0 {
		errs = append(errs, errors.New("sync_policy.max_prune must be zero or positive"))
	}
	var err error
	if app.SyncPolicy.HealthTimeout, err = durationOr(sp.HealthTimeout, DefaultHealthTimeout); err != nil {
		errs = append(errs, fmt.Errorf("sync_policy.health_timeout: %w", err))
	}
	if sp.Automated != nil {
		app.SyncPolicy.Automated = &Automated{
			Prune:    boolOr(sp.Automated.Prune, false),
			SelfHeal: boolOr(sp.Automated.SelfHeal, false),
		}
	}
	r := sp.Retry
	if r == nil {
		r = &retryBlock{}
	}
	app.SyncPolicy.Retry = Retry{Limit: intOr(r.Limit, 5), Factor: 2}
	if r.Factor != nil {
		app.SyncPolicy.Retry.Factor = *r.Factor
	}
	if app.SyncPolicy.Retry.Backoff, err = durationOr(r.Backoff, 10*time.Second); err != nil {
		errs = append(errs, fmt.Errorf("sync_policy.retry.backoff: %w", err))
	}
	if app.SyncPolicy.Retry.Max, err = durationOr(r.Max, 5*time.Minute); err != nil {
		errs = append(errs, fmt.Errorf("sync_policy.retry.max: %w", err))
	}
	if app.SyncPolicy.Retry.Factor < 1 {
		errs = append(errs, errors.New("sync_policy.retry.factor must be at least 1"))
	}

	// Ignore differences.
	for i, ig := range ab.IgnoreDifferences {
		if len(ig.Paths) == 0 {
			errs = append(errs, fmt.Errorf("ignore_differences[%d]: paths must not be empty", i))
		}
		app.IgnoreDifferences = append(app.IgnoreDifferences, IgnoreDifferences{
			Job:   strOr(ig.Job, ""),
			Paths: ig.Paths,
		})
	}

	return app, errs
}

func buildNotification(nb notificationBlock) (Notification, []error) {
	var errs []error
	n := Notification{
		Name:         nb.Name,
		Type:         nb.Type,
		URL:          nb.URL,
		Secret:       strOr(nb.Secret, ""),
		Events:       nb.Events,
		Applications: nb.Applications,
	}
	if !nameRe.MatchString(nb.Name) {
		errs = append(errs, errors.New("name must be lowercase letters, digits and dashes"))
	}
	switch n.Type {
	case NotifySlack, NotifyDiscord, NotifyWebhook:
	default:
		errs = append(errs, fmt.Errorf("type %q is not supported (slack, discord or webhook)", n.Type))
	}
	if u, err := url.Parse(n.URL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		errs = append(errs, errors.New("url must be an http or https URL"))
	}
	if len(n.Events) == 0 {
		n.Events = append([]string{}, DefaultEvents...)
	}
	for _, e := range n.Events {
		if !contains(Events, e) {
			errs = append(errs, fmt.Errorf("unknown event %q (known events: %s)", e, strings.Join(Events, ", ")))
		}
	}
	return n, errs
}

func buildCommitStatus(repoURL string, b *commitStatusBlock) (*CommitStatus, error) {
	cs := &CommitStatus{
		Provider:   strOr(b.Provider, ""),
		Token:      strOr(b.Token, ""),
		APIURL:     strings.TrimRight(strOr(b.APIURL, ""), "/"),
		Repository: strings.Trim(strOr(b.Repository, ""), "/"),
	}
	host, repoPath := RepoHostPath(repoURL)
	if cs.Provider == "" {
		switch host {
		case "github.com":
			cs.Provider = ProviderGitHub
		case "gitlab.com":
			cs.Provider = ProviderGitLab
		case "codeberg.org":
			cs.Provider = ProviderGitea
		default:
			return cs, errors.New("set provider to github, gitlab or gitea: it cannot be guessed from the repository URL")
		}
	}
	if cs.Repository == "" {
		if repoPath == "" {
			return cs, errors.New("set repository (for example \"acme/deploy\"): it cannot be read from the repository URL")
		}
		cs.Repository = repoPath
	}
	if cs.APIURL == "" {
		if host == "" {
			return cs, errors.New("set api_url: it cannot be guessed from the repository URL")
		}
		switch cs.Provider {
		case ProviderGitHub:
			cs.APIURL = "https://api.github.com"
			if host != "github.com" {
				cs.APIURL = "https://" + host + "/api/v3"
			}
		case ProviderGitLab:
			cs.APIURL = "https://" + host + "/api/v4"
		case ProviderGitea:
			cs.APIURL = "https://" + host + "/api/v1"
		}
	}
	switch cs.Provider {
	case ProviderGitHub, ProviderGitLab, ProviderGitea:
	default:
		return cs, fmt.Errorf("provider %q is not supported (github, gitlab or gitea)", cs.Provider)
	}
	if cs.Token == "" {
		return cs, errors.New("token must not be empty")
	}
	if u, err := url.Parse(cs.APIURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return cs, fmt.Errorf("api_url %q must be an http or https URL", cs.APIURL)
	}
	return cs, nil
}

// RepoHostPath extracts the host and the repository path ("acme/deploy")
// from an HTTPS, SSH or scp-like Git URL. It returns empty strings when the
// URL has no host, such as a local path.
func RepoHostPath(raw string) (host, repoPath string) {
	var p string
	switch {
	case strings.Contains(raw, "://"):
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "file" {
			return "", ""
		}
		host, p = u.Hostname(), u.Path
	case strings.Contains(raw, ":") && !strings.HasPrefix(raw, "/"):
		// scp-like syntax: git@github.com:acme/deploy.git
		h, rest, _ := strings.Cut(raw, ":")
		if i := strings.LastIndex(h, "@"); i >= 0 {
			h = h[i+1:]
		}
		host, p = h, rest
	default:
		return "", ""
	}
	p = strings.TrimSuffix(strings.Trim(p, "/"), ".git")
	if !strings.Contains(p, "/") {
		return host, ""
	}
	return host, p
}

func validateRepoURL(u string) error {
	switch {
	case u == "":
		return errors.New("URL must not be empty")
	case strings.HasPrefix(u, "-"):
		return errors.New("URL must not start with a dash")
	case strings.ContainsAny(u, " \t\n"):
		return errors.New("URL must not contain whitespace")
	}
	return nil
}

// cleanRelPath normalizes a repository-relative path and rejects paths that
// escape the repository.
func cleanRelPath(p string) (string, error) {
	if path.IsAbs(p) {
		return "", fmt.Errorf("%q must be relative to the repository root", p)
	}
	c := path.Clean(p)
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("%q points outside the repository", p)
	}
	return c, nil
}

func strOr(p *string, def string) string {
	if p == nil || *p == "" {
		return def
	}
	return *p
}

func boolOr(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func intOr(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

func durationOr(p *string, def time.Duration) (time.Duration, error) {
	if p == nil || *p == "" {
		return def, nil
	}
	d, err := time.ParseDuration(*p)
	if err != nil {
		return 0, fmt.Errorf("%q is not a duration (examples: 30s, 5m, 1h)", *p)
	}
	if d < 0 {
		return 0, fmt.Errorf("%q must not be negative", *p)
	}
	return d, nil
}
