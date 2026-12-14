package agent

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/CaravanOss/caravan/internal/config"
)

// ErrManaged is returned when a change concerns what a control plane
// manages.
var ErrManaged = errors.New("applications and repositories are managed by the control plane")

// remoteConfig is what the control plane gave the agent to deploy.
type remoteConfig struct {
	repos []config.RepositoryDoc
	apps  []config.ApplicationDoc
}

// Manage hands the applications and repositories of the agent over to its
// control plane. The local configuration must not declare any: an agent has
// a single source for what it deploys. Until ApplyRemote is called, the
// agent deploys nothing.
func (a *Agent) Manage() error {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	cfg := a.Config()
	if len(cfg.Applications) > 0 || len(cfg.Repositories) > 0 {
		where := "the web interface"
		if a.mode == ModeFile {
			where = a.path
		}
		return fmt.Errorf("this agent is enrolled with a control plane, which gives it its applications and repositories; remove those declared in %s, or rejoin without a control plane", where)
	}
	a.mu.Lock()
	a.remote = &remoteConfig{}
	a.mu.Unlock()
	return nil
}

// Managed reports whether a control plane gives the agent its applications.
func (a *Agent) Managed() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.remote != nil
}

// ApplyRemote deploys the applications and repositories the control plane
// gave. An invalid configuration is refused and the current one stays.
func (a *Agent) ApplyRemote(repos []config.RepositoryDoc, apps []config.ApplicationDoc) error {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	if !a.Managed() {
		return errors.New("this agent is not managed by a control plane")
	}
	r := &remoteConfig{repos: repos, apps: apps}
	cfg, err := a.withRemote(a.Config(), r)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.remote = r
	a.mu.Unlock()
	return a.apply(cfg)
}

func (a *Agent) withRemote(cfg *config.Config, r *remoteConfig) (*config.Config, error) {
	return config.WithRemote(cfg, r.repos, r.apps, a.remoteSecretsDir())
}

func (a *Agent) remoteSecretsDir() string {
	return filepath.Join(a.Config().Agent.DataDir, "controlplane", "secrets")
}

// unmanaged refuses changes to applications and repositories of a managed
// agent.
func (a *Agent) unmanaged() error {
	if a.Managed() {
		return ErrManaged
	}
	return nil
}

func (a *Agent) remoteConfig() *remoteConfig {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.remote
}
