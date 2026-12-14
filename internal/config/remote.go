package config

import (
	"os"
)

// WithRemote returns a copy of a local configuration whose repositories and
// applications are replaced with those a control plane gave. Applications
// are deployed to the local cluster. SSH keys are written in secretsDir.
func WithRemote(local *Config, repos []RepositoryDoc, apps []ApplicationDoc, secretsDir string) (*Config, error) {
	doc := &Document{Cluster: ClusterDoc{Name: local.Cluster.Name}, Repositories: repos, Applications: apps}
	remote, err := FromDocument(doc, Process{}, secretsDir)
	if err != nil {
		return nil, err
	}
	out := *local
	out.Repositories = remote.Repositories
	out.Applications = remote.Applications
	return &out, nil
}

// ValidateRemote checks repositories and applications as an agent would,
// without keeping anything on disk.
func ValidateRemote(repos []RepositoryDoc, apps []ApplicationDoc) error {
	dir, err := os.MkdirTemp("", "caravan-validate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	_, err = FromDocument(&Document{Repositories: repos, Applications: apps}, Process{}, dir)
	return err
}
