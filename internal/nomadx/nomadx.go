// Package nomadx is Caravan's adapter to the Nomad HTTP API.
//
// Every call Caravan makes to Nomad goes through the Cluster interface, which
// keeps the reconciliation logic testable with an in-memory fake.
package nomadx

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/nomad/api"

	"github.com/CaravanOss/caravan/internal/config"
)

// ErrNotFound is returned when a job, deployment or variable does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when a check-and-set write lost a race with another
// writer.
var ErrConflict = errors.New("the object was modified concurrently")

// RegisterOptions controls a job registration.
type RegisterOptions struct {
	// ModifyIndex is the JobModifyIndex the job must still have for the
	// registration to succeed (zero means the job must not exist).
	ModifyIndex    uint64
	PreserveCounts bool
	Submission     *api.JobSubmission
}

// Info describes the connected cluster.
type Info struct {
	Address string `json:"address"`
	Region  string `json:"region"`
	Version string `json:"version"`
	Leader  string `json:"leader"`
}

// Cluster is the subset of the Nomad API used by Caravan.
type Cluster interface {
	Info(ctx context.Context) (Info, error)
	ParseJob(ctx context.Context, hcl, variables string) (*api.Job, error)
	GetJob(ctx context.Context, namespace, id string) (*api.Job, error)
	Plan(ctx context.Context, job *api.Job) (*api.JobPlanResponse, error)
	Register(ctx context.Context, job *api.Job, opts RegisterOptions) error
	Deregister(ctx context.Context, namespace, id string, purge bool) error
	Allocations(ctx context.Context, namespace, id string) ([]*api.AllocationListStub, error)
	LatestDeployment(ctx context.Context, namespace, id string) (*api.Deployment, error)
	PromoteDeployment(ctx context.Context, namespace, deploymentID string) error
	EnsureNamespace(ctx context.Context, name string) (bool, error)
	NamespaceExists(ctx context.Context, name string) (bool, error)
	ReadVariable(ctx context.Context, namespace, path string) (*api.Variable, error)
	WriteVariable(ctx context.Context, v *api.Variable) error
	DeleteVariable(ctx context.Context, namespace, path string, modifyIndex uint64) error
	ListVariables(ctx context.Context, namespace, prefix string) ([]*api.VariableMetadata, error)
}

// Client implements Cluster with the official Nomad API client.
type Client struct {
	c       *api.Client
	address string
}

// New connects to the cluster described by cfg. Unset values fall back to the
// standard NOMAD_* environment variables.
func New(cfg config.Cluster) (*Client, error) {
	conf := api.DefaultConfig()
	if cfg.Address != "" {
		conf.Address = cfg.Address
	}
	if cfg.Token != "" {
		conf.SecretID = cfg.Token
	}
	if cfg.Region != "" {
		conf.Region = cfg.Region
	}
	if cfg.CACert != "" {
		conf.TLSConfig.CACert = cfg.CACert
	}
	if cfg.TLSServerName != "" {
		conf.TLSConfig.TLSServerName = cfg.TLSServerName
	}
	if cfg.TLSSkipVerify {
		conf.TLSConfig.Insecure = true
	}
	c, err := api.NewClient(conf)
	if err != nil {
		return nil, fmt.Errorf("creating Nomad client: %w", err)
	}
	return &Client{c: c, address: conf.Address}, nil
}

func q(ctx context.Context, ns string) *api.QueryOptions {
	return (&api.QueryOptions{Namespace: ns}).WithContext(ctx)
}

func w(ctx context.Context, ns string) *api.WriteOptions {
	return (&api.WriteOptions{Namespace: ns}).WithContext(ctx)
}

// isNotFound reports whether a Nomad API error is a 404.
func isNotFound(err error) bool {
	if err == nil {
		return false
	}
	var ure api.UnexpectedResponseError
	if errors.As(err, &ure) && ure.HasStatusCode() {
		return ure.StatusCode() == 404
	}
	var urep *api.UnexpectedResponseError
	if errors.As(err, &urep) && urep.HasStatusCode() {
		return urep.StatusCode() == 404
	}
	return strings.Contains(err.Error(), "404")
}

// Info implements Cluster.
func (c *Client) Info(ctx context.Context) (Info, error) {
	info := Info{Address: c.address}
	leader, err := c.c.Status().Leader()
	if err != nil {
		return info, err
	}
	info.Leader = leader
	if self, err := c.c.Agent().Self(); err == nil && self.Member.Tags != nil {
		info.Version = self.Member.Tags["build"]
		info.Region = self.Member.Tags["region"]
	}
	return info, nil
}

// ParseJob implements Cluster.
func (c *Client) ParseJob(ctx context.Context, hcl, variables string) (*api.Job, error) {
	job, err := c.c.Jobs().ParseHCLOpts(&api.JobsParseRequest{
		JobHCL:       hcl,
		Variables:    variables,
		Canonicalize: true,
	})
	if err != nil {
		return nil, cleanError(err)
	}
	return job, nil
}

// GetJob implements Cluster.
func (c *Client) GetJob(ctx context.Context, ns, id string) (*api.Job, error) {
	job, _, err := c.c.Jobs().Info(id, q(ctx, ns))
	if isNotFound(err) {
		return nil, ErrNotFound
	}
	return job, err
}

// Plan implements Cluster.
func (c *Client) Plan(ctx context.Context, job *api.Job) (*api.JobPlanResponse, error) {
	resp, _, err := c.c.Jobs().PlanOpts(job, &api.PlanOptions{Diff: true}, w(ctx, *job.Namespace))
	if err != nil {
		return nil, cleanError(err)
	}
	return resp, nil
}

// Register implements Cluster.
func (c *Client) Register(ctx context.Context, job *api.Job, opts RegisterOptions) error {
	_, _, err := c.c.Jobs().RegisterOpts(job, &api.RegisterOptions{
		EnforceIndex:   true,
		ModifyIndex:    opts.ModifyIndex,
		PreserveCounts: opts.PreserveCounts,
		Submission:     opts.Submission,
	}, w(ctx, *job.Namespace))
	if err != nil && strings.Contains(err.Error(), "Enforcing job modify index") {
		return ErrConflict
	}
	return cleanError(err)
}

// Deregister implements Cluster.
func (c *Client) Deregister(ctx context.Context, ns, id string, purge bool) error {
	_, _, err := c.c.Jobs().Deregister(id, purge, w(ctx, ns))
	if isNotFound(err) {
		return nil
	}
	return cleanError(err)
}

// Allocations implements Cluster.
func (c *Client) Allocations(ctx context.Context, ns, id string) ([]*api.AllocationListStub, error) {
	allocs, _, err := c.c.Jobs().Allocations(id, false, q(ctx, ns))
	if isNotFound(err) {
		return nil, nil
	}
	return allocs, err
}

// LatestDeployment implements Cluster.
func (c *Client) LatestDeployment(ctx context.Context, ns, id string) (*api.Deployment, error) {
	d, _, err := c.c.Jobs().LatestDeployment(id, q(ctx, ns))
	if isNotFound(err) {
		return nil, nil
	}
	return d, err
}

// PromoteDeployment implements Cluster.
func (c *Client) PromoteDeployment(ctx context.Context, ns, deploymentID string) error {
	_, _, err := c.c.Deployments().PromoteAll(deploymentID, w(ctx, ns))
	return cleanError(err)
}

// NamespaceExists implements Cluster.
func (c *Client) NamespaceExists(ctx context.Context, name string) (bool, error) {
	_, _, err := c.c.Namespaces().Info(name, q(ctx, ""))
	if isNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// EnsureNamespace implements Cluster.
func (c *Client) EnsureNamespace(ctx context.Context, name string) (bool, error) {
	exists, err := c.NamespaceExists(ctx, name)
	if err != nil || exists {
		return false, err
	}
	_, err = c.c.Namespaces().Register(&api.Namespace{
		Name:        name,
		Description: "Created by Caravan",
	}, w(ctx, ""))
	return err == nil, cleanError(err)
}

// ReadVariable implements Cluster.
func (c *Client) ReadVariable(ctx context.Context, ns, path string) (*api.Variable, error) {
	v, _, err := c.c.Variables().Read(path, q(ctx, ns))
	if errors.Is(err, api.ErrVariablePathNotFound) || isNotFound(err) {
		return nil, ErrNotFound
	}
	return v, err
}

// WriteVariable implements Cluster. It is a check-and-set write against
// v.ModifyIndex (zero means the variable must not exist yet).
func (c *Client) WriteVariable(ctx context.Context, v *api.Variable) error {
	var err error
	if v.ModifyIndex == 0 {
		_, _, err = c.c.Variables().CheckedCreate(v, w(ctx, v.Namespace))
	} else {
		_, _, err = c.c.Variables().CheckedUpdate(v, w(ctx, v.Namespace))
	}
	var cas api.ErrCASConflict
	if errors.As(err, &cas) {
		return ErrConflict
	}
	return err
}

// DeleteVariable implements Cluster.
func (c *Client) DeleteVariable(ctx context.Context, ns, path string, modifyIndex uint64) error {
	_, err := c.c.Variables().CheckedDelete(path, modifyIndex, w(ctx, ns))
	var cas api.ErrCASConflict
	if errors.As(err, &cas) {
		return ErrConflict
	}
	if isNotFound(err) {
		return nil
	}
	return err
}

// ListVariables implements Cluster.
func (c *Client) ListVariables(ctx context.Context, ns, prefix string) ([]*api.VariableMetadata, error) {
	vars, _, err := c.c.Variables().PrefixList(prefix, q(ctx, ns))
	if isNotFound(err) {
		return nil, nil
	}
	return vars, err
}

// cleanError strips the HTTP framing Nomad adds to API errors so messages
// shown to users read naturally.
func cleanError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if i := strings.Index(msg, "): "); i >= 0 && strings.HasPrefix(msg, "Unexpected response code") {
		msg = msg[i+3:]
	}
	return errors.New(strings.TrimSpace(msg))
}
