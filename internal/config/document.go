package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/zclconf/go-cty/cty"
)

// Document is the configuration edited from the web interface. It holds the
// same settings as a configuration file, except the agent's own process
// settings (listen address, data directory, API token), which come from
// flags and environment variables.
//
// Secrets are plain text in memory; the store encrypts them on disk and the
// API never returns them.
type Document struct {
	Cluster       ClusterDoc        `json:"cluster"`
	Settings      SettingsDoc       `json:"settings"`
	Repositories  []RepositoryDoc   `json:"repositories"`
	Applications  []ApplicationDoc  `json:"applications"`
	Notifications []NotificationDoc `json:"notifications"`
}

// ClusterDoc is the Nomad cluster managed by the agent.
type ClusterDoc struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Token   string `json:"token,omitempty"`
	Region  string `json:"region"`
	// CACert is the PEM content of the CA certificate.
	CACert string `json:"caCert"`
	// TLSServerName is checked in Nomad's certificate instead of the
	// address host, like NOMAD_TLS_SERVER_NAME (e.g. server.global.nomad).
	TLSServerName string `json:"tlsServerName"`
	TLSSkipVerify bool   `json:"tlsSkipVerify"`
}

// SettingsDoc holds the agent settings that can change while it runs.
type SettingsDoc struct {
	PollInterval   string `json:"pollInterval"`
	WebhookSecret  string `json:"webhookSecret,omitempty"`
	StateNamespace string `json:"stateNamespace"`
	ExternalURL    string `json:"externalUrl"`
	MetricsToken   string `json:"metricsToken,omitempty"`
	Console        bool   `json:"console"`
}

// RepositoryDoc holds the credentials of a Git repository.
type RepositoryDoc struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
	// SSHKey is the PEM content of the private key.
	SSHKey       string           `json:"sshKey,omitempty"`
	CommitStatus *CommitStatusDoc `json:"commitStatus,omitempty"`
}

// CommitStatusDoc configures commit statuses for a repository.
type CommitStatusDoc struct {
	Provider   string `json:"provider"`
	Token      string `json:"token,omitempty"`
	APIURL     string `json:"apiUrl"`
	Repository string `json:"repository"`
}

// ApplicationDoc is an application.
type ApplicationDoc struct {
	Name     string            `json:"name"`
	Project  string            `json:"project"`
	Repo     string            `json:"repo"`
	Revision string            `json:"revision"`
	Path     string            `json:"path"`
	Include  []string          `json:"include"`
	VarFiles []string          `json:"varFiles"`
	Vars     map[string]string `json:"vars"`

	Namespace string `json:"namespace"`

	AutoSync        bool   `json:"autoSync"`
	Prune           bool   `json:"prune"`
	SelfHeal        bool   `json:"selfHeal"`
	CreateNamespace bool   `json:"createNamespace"`
	AdoptExisting   bool   `json:"adoptExisting"`
	PrunePurge      bool   `json:"prunePurge"`
	MaxPrune        int    `json:"maxPrune"`
	HealthTimeout   string `json:"healthTimeout"`
	RetryLimit      *int   `json:"retryLimit,omitempty"`

	IgnoreDifferences []IgnoreDoc `json:"ignoreDifferences"`
}

// IgnoreDoc is an ignore_differences rule.
type IgnoreDoc struct {
	Job   string   `json:"job"`
	Paths []string `json:"paths"`
}

// NotificationDoc is a notification channel.
type NotificationDoc struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	URL          string   `json:"url,omitempty"`
	Secret       string   `json:"secret,omitempty"`
	Events       []string `json:"events"`
	Applications []string `json:"applications"`
}

// Secrets returns pointers to every secret of the document, so they can be
// encrypted, redacted or kept unchanged in one place.
func (d *Document) Secrets() []*string {
	out := []*string{&d.Cluster.Token, &d.Settings.WebhookSecret, &d.Settings.MetricsToken}
	for i := range d.Repositories {
		r := &d.Repositories[i]
		out = append(out, &r.Password, &r.SSHKey)
		if r.CommitStatus != nil {
			out = append(out, &r.CommitStatus.Token)
		}
	}
	for i := range d.Notifications {
		n := &d.Notifications[i]
		// Chat webhook URLs embed their credentials.
		out = append(out, &n.URL, &n.Secret)
	}
	return out
}

// Process holds the agent settings that come from flags and the environment
// when the configuration is edited from the web interface.
type Process struct {
	Listen   string
	DataDir  string
	APIToken string
}

var safeFileRe = regexp.MustCompile(`[^a-z0-9-]`)

// FromDocument validates a document and returns the configuration it
// describes. Certificates and SSH keys are written as files under
// secretsDir, because Nomad and Git read them from files.
func FromDocument(doc *Document, proc Process, secretsDir string) (*Config, error) {
	ui := true
	raw := fileConfig{
		Agent: &agentBlock{
			Listen:         ptr(proc.Listen),
			DataDir:        ptr(proc.DataDir),
			APIToken:       ptr(proc.APIToken),
			UI:             &ui,
			PollInterval:   ptr(doc.Settings.PollInterval),
			WebhookSecret:  ptr(doc.Settings.WebhookSecret),
			StateNamespace: ptr(doc.Settings.StateNamespace),
			ExternalURL:    ptr(doc.Settings.ExternalURL),
			MetricsToken:   ptr(doc.Settings.MetricsToken),
			Console:        &doc.Settings.Console,
		},
	}

	files := map[string]string{}
	c := doc.Cluster
	name := c.Name
	if name == "" {
		name = DefaultClusterName
	}
	cb := clusterBlock{
		Name:          name,
		Address:       ptr(c.Address),
		Token:         ptr(c.Token),
		Region:        ptr(c.Region),
		TLSServerName: ptr(c.TLSServerName),
		TLSSkipVerify: &c.TLSSkipVerify,
	}
	if c.CACert != "" {
		f := filepath.Join(secretsDir, "nomad-ca.pem")
		files[f] = c.CACert
		cb.CACert = &f
	}
	raw.Clusters = []clusterBlock{cb}

	for _, r := range doc.Repositories {
		rb := repositoryBlock{Name: r.Name, URL: r.URL, Username: ptr(r.Username), Password: ptr(r.Password)}
		if r.SSHKey != "" {
			f := filepath.Join(secretsDir, "ssh-"+safeFileRe.ReplaceAllString(r.Name, "_")+".key")
			key := r.SSHKey
			if key[len(key)-1] != '\n' {
				key += "\n" // ssh refuses keys without a final newline.
			}
			files[f] = key
			rb.SSHKeyFile = &f
		}
		if cs := r.CommitStatus; cs != nil {
			rb.CommitStatus = &commitStatusBlock{
				Provider: ptr(cs.Provider), Token: ptr(cs.Token), APIURL: ptr(cs.APIURL), Repository: ptr(cs.Repository),
			}
		}
		raw.Repositories = append(raw.Repositories, rb)
	}

	for _, a := range doc.Applications {
		ab := applicationBlock{
			Name:    a.Name,
			Project: ptr(a.Project),
			Source: sourceBlock{
				Repo:     a.Repo,
				Revision: ptr(a.Revision),
				Path:     ptr(a.Path),
				Include:  a.Include,
				VarFiles: append([]string{}, a.VarFiles...),
				Vars:     cty.NullVal(cty.DynamicPseudoType),
			},
			Destination: &destinationBlock{Namespace: ptr(a.Namespace)},
			SyncPolicy: &syncPolicyBlock{
				CreateNamespace: &a.CreateNamespace,
				PrunePurge:      &a.PrunePurge,
				AdoptExisting:   &a.AdoptExisting,
				MaxPrune:        &a.MaxPrune,
				HealthTimeout:   ptr(a.HealthTimeout),
			},
		}
		if len(a.Vars) > 0 {
			vals := map[string]cty.Value{}
			for k, v := range a.Vars {
				vals[k] = stringOrNumber(v)
			}
			ab.Source.Vars = cty.ObjectVal(vals)
		}
		if a.AutoSync {
			ab.SyncPolicy.Automated = &automatedBlock{Prune: &a.Prune, SelfHeal: &a.SelfHeal}
		}
		if a.RetryLimit != nil {
			ab.SyncPolicy.Retry = &retryBlock{Limit: a.RetryLimit}
		}
		for _, ig := range a.IgnoreDifferences {
			ab.IgnoreDifferences = append(ab.IgnoreDifferences, ignoreBlock{Job: ptr(ig.Job), Paths: ig.Paths})
		}
		raw.Applications = append(raw.Applications, ab)
	}

	for _, n := range doc.Notifications {
		raw.Notifications = append(raw.Notifications, notificationBlock{
			Name: n.Name, Type: n.Type, URL: n.URL, Secret: ptr(n.Secret), Events: n.Events, Applications: n.Applications,
		})
	}

	cfg, err := build(&raw)
	if err != nil {
		return nil, err
	}

	if len(files) > 0 {
		if err := os.MkdirAll(secretsDir, 0o700); err != nil {
			return nil, err
		}
	}
	for f, content := range files {
		if err := writeFileAtomic(f, []byte(content), 0o600); err != nil {
			return nil, fmt.Errorf("writing %s: %w", f, err)
		}
	}
	return cfg, nil
}

// stringOrNumber keeps numbers typed so they can feed number variables of
// job files; HCL converts them back to strings where a string is expected.
func stringOrNumber(v string) cty.Value {
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		if n, err := cty.ParseNumberVal(v); err == nil {
			return n
		}
	}
	switch v {
	case "true":
		return cty.True
	case "false":
		return cty.False
	}
	return cty.StringVal(v)
}

func ptr[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

func writeFileAtomic(name string, data []byte, perm os.FileMode) error {
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

// ToDocument describes a configuration loaded from a file, for display. Its
// secrets are not included; SecretSet tells which ones are set.
func ToDocument(cfg *Config) *Document {
	d := &Document{
		Cluster: ClusterDoc{
			Name: cfg.Cluster.Name, Address: cfg.Cluster.Address, Region: cfg.Cluster.Region,
			TLSServerName: cfg.Cluster.TLSServerName,
			TLSSkipVerify: cfg.Cluster.TLSSkipVerify, Token: mark(cfg.Cluster.Token), CACert: cfg.Cluster.CACert,
		},
		Settings: SettingsDoc{
			PollInterval: cfg.Agent.PollInterval.String(), StateNamespace: cfg.Agent.StateNamespace,
			ExternalURL: cfg.Agent.ExternalURL, WebhookSecret: mark(cfg.Agent.WebhookSecret), MetricsToken: mark(cfg.Agent.MetricsToken),
			Console: cfg.Agent.Console,
		},
		Repositories:  []RepositoryDoc{},
		Applications:  []ApplicationDoc{},
		Notifications: []NotificationDoc{},
	}
	for _, r := range cfg.Repositories {
		rd := RepositoryDoc{Name: r.Name, URL: r.URL, Username: r.Username, Password: mark(r.Password), SSHKey: mark(r.SSHKeyFile)}
		if cs := r.CommitStatus; cs != nil {
			rd.CommitStatus = &CommitStatusDoc{Provider: cs.Provider, APIURL: cs.APIURL, Repository: cs.Repository, Token: mark(cs.Token)}
		}
		d.Repositories = append(d.Repositories, rd)
	}
	for _, a := range cfg.Applications {
		ad := ApplicationDoc{
			Name: a.Name, Project: a.Project, Repo: a.Source.Repo, Revision: a.Source.Revision, Path: a.Source.Path,
			Include: a.Source.Include, VarFiles: a.Source.VarFiles, Vars: map[string]string{}, Namespace: a.Destination.Namespace,
			CreateNamespace: a.SyncPolicy.CreateNamespace, AdoptExisting: a.SyncPolicy.AdoptExisting, PrunePurge: a.SyncPolicy.PrunePurge,
			MaxPrune: a.SyncPolicy.MaxPrune, HealthTimeout: a.SyncPolicy.HealthTimeout.String(), IgnoreDifferences: []IgnoreDoc{},
		}
		limit := a.SyncPolicy.Retry.Limit
		ad.RetryLimit = &limit
		if au := a.SyncPolicy.Automated; au != nil {
			ad.AutoSync, ad.Prune, ad.SelfHeal = true, au.Prune, au.SelfHeal
		}
		for k, v := range a.Source.Vars {
			ad.Vars[k] = ctyString(v)
		}
		for _, ig := range a.IgnoreDifferences {
			ad.IgnoreDifferences = append(ad.IgnoreDifferences, IgnoreDoc{Job: ig.Job, Paths: ig.Paths})
		}
		d.Applications = append(d.Applications, ad)
	}
	for _, n := range cfg.Notifications {
		d.Notifications = append(d.Notifications, NotificationDoc{
			Name: n.Name, Type: n.Type, URL: mark(n.URL), Secret: mark(n.Secret), Events: n.Events, Applications: n.Applications,
		})
	}
	return d
}

// SecretPlaceholder replaces secrets in documents returned by the API. Sent
// back unchanged, it keeps the stored secret.
const SecretPlaceholder = "__secret__"

func mark(s string) string {
	if s == "" {
		return ""
	}
	return SecretPlaceholder
}

// Redact replaces every secret of a document by SecretPlaceholder.
func (d *Document) Redact() {
	for _, p := range d.Secrets() {
		*p = mark(*p)
	}
}

func ctyString(v cty.Value) string {
	if v.IsNull() || !v.IsKnown() {
		return ""
	}
	switch v.Type() {
	case cty.String:
		return v.AsString()
	case cty.Number:
		return v.AsBigFloat().Text('f', -1)
	case cty.Bool:
		if v.True() {
			return "true"
		}
		return "false"
	}
	return v.GoString()
}
