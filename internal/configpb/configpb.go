// Package configpb converts between the control plane API and the agent's
// configuration documents.
package configpb

import (
	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/internal/config"
)

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// RepositoryToDoc converts a repository. Unset secrets become empty.
func RepositoryToDoc(r *v1.Repository) config.RepositoryDoc {
	d := config.RepositoryDoc{Name: r.Name, URL: r.Url, Username: r.Username, Password: str(r.Password), SSHKey: str(r.SshKey)}
	if cs := r.CommitStatus; cs != nil {
		d.CommitStatus = &config.CommitStatusDoc{Provider: cs.Provider, APIURL: cs.ApiUrl, Repository: cs.Repository, Token: str(cs.Token)}
	}
	return d
}

// RepositoryFromDoc converts a repository. With secrets false, the secrets
// are left out and only flagged as set.
func RepositoryFromDoc(d config.RepositoryDoc, secrets bool) *v1.Repository {
	r := &v1.Repository{Name: d.Name, Url: d.URL, Username: d.Username, PasswordSet: d.Password != "", SshKeySet: d.SSHKey != ""}
	if secrets {
		r.Password, r.SshKey = &d.Password, &d.SSHKey
	}
	if cs := d.CommitStatus; cs != nil {
		r.CommitStatus = &v1.CommitStatus{Provider: cs.Provider, ApiUrl: cs.APIURL, Repository: cs.Repository, TokenSet: cs.Token != ""}
		if secrets {
			r.CommitStatus.Token = &cs.Token
		}
	}
	return r
}

// ApplicationToDoc converts an application.
func ApplicationToDoc(a *v1.Application) config.ApplicationDoc {
	d := config.ApplicationDoc{
		Name: a.Name, Project: a.Project, Repo: a.Repo, Revision: a.Revision, Path: a.Path,
		Include: a.Include, VarFiles: a.VarFiles, Vars: a.Vars, Namespace: a.Namespace,
		IgnoreDifferences: []config.IgnoreDoc{},
	}
	if p := a.SyncPolicy; p != nil {
		d.AutoSync, d.Prune, d.SelfHeal = p.AutoSync, p.Prune, p.SelfHeal
		d.CreateNamespace, d.AdoptExisting, d.PrunePurge = p.CreateNamespace, p.AdoptExisting, p.PrunePurge
		d.MaxPrune, d.HealthTimeout = int(p.MaxPrune), p.HealthTimeout
		if p.RetryLimit != nil {
			n := int(*p.RetryLimit)
			d.RetryLimit = &n
		}
	}
	for _, ig := range a.IgnoreDifferences {
		d.IgnoreDifferences = append(d.IgnoreDifferences, config.IgnoreDoc{Job: ig.Job, Paths: ig.Paths})
	}
	return d
}

// ApplicationFromDoc converts an application of a cluster.
func ApplicationFromDoc(d config.ApplicationDoc, cluster string) *v1.Application {
	a := &v1.Application{
		Name: d.Name, Cluster: cluster, Project: d.Project, Repo: d.Repo, Revision: d.Revision, Path: d.Path,
		Include: d.Include, VarFiles: d.VarFiles, Vars: d.Vars, Namespace: d.Namespace,
		SyncPolicy: &v1.SyncPolicy{
			AutoSync: d.AutoSync, Prune: d.Prune, SelfHeal: d.SelfHeal, CreateNamespace: d.CreateNamespace,
			AdoptExisting: d.AdoptExisting, PrunePurge: d.PrunePurge, MaxPrune: int32(d.MaxPrune), HealthTimeout: d.HealthTimeout,
		},
	}
	if d.RetryLimit != nil {
		n := int32(*d.RetryLimit)
		a.SyncPolicy.RetryLimit = &n
	}
	for _, ig := range d.IgnoreDifferences {
		a.IgnoreDifferences = append(a.IgnoreDifferences, &v1.IgnoreDifferences{Job: ig.Job, Paths: ig.Paths})
	}
	return a
}

// FromSnapshot returns the documents of a configuration snapshot.
func FromSnapshot(s *v1.ConfigSnapshot) ([]config.RepositoryDoc, []config.ApplicationDoc) {
	repos := make([]config.RepositoryDoc, 0, len(s.Repositories))
	for _, r := range s.Repositories {
		repos = append(repos, RepositoryToDoc(r))
	}
	apps := make([]config.ApplicationDoc, 0, len(s.Applications))
	for _, a := range s.Applications {
		apps = append(apps, ApplicationToDoc(a))
	}
	return repos, apps
}
