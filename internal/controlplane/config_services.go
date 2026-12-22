package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/configpb"
	"github.com/CaravanOss/caravan/internal/controlplane/db"
	"github.com/CaravanOss/caravan/internal/controlplane/db/dbq"
)

// sealRepository encrypts the secrets of a repository document.
func (s *Server) sealRepository(d config.RepositoryDoc) config.RepositoryDoc {
	seal := func(v string) string {
		if v == "" {
			return ""
		}
		return s.box.Seal([]byte(v))
	}
	d.Password, d.SSHKey = seal(d.Password), seal(d.SSHKey)
	if d.CommitStatus != nil {
		cs := *d.CommitStatus
		cs.Token = seal(cs.Token)
		d.CommitStatus = &cs
	}
	return d
}

// openRepository decrypts the secrets of a stored repository.
func (s *Server) openRepository(raw []byte) (config.RepositoryDoc, error) {
	var d config.RepositoryDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		return d, err
	}
	open := func(v string) (string, error) {
		if v == "" {
			return "", nil
		}
		b, err := s.box.Open(v)
		return string(b), err
	}
	var err error
	if d.Password, err = open(d.Password); err != nil {
		return d, err
	}
	if d.SSHKey, err = open(d.SSHKey); err != nil {
		return d, err
	}
	if d.CommitStatus != nil {
		cs := *d.CommitStatus
		if cs.Token, err = open(cs.Token); err != nil {
			return d, err
		}
		d.CommitStatus = &cs
	}
	return d, nil
}

func invalid(err error) error { return connect.NewError(connect.CodeInvalidArgument, err) }

// errNameTaken rolls back a creation whose name is already used.
var errNameTaken = errors.New("the name is taken")

type repositoryService struct{ s *Server }

func (r *repositoryService) ListRepositories(ctx context.Context, _ *connect.Request[v1.ListRepositoriesRequest]) (*connect.Response[v1.ListRepositoriesResponse], error) {
	rows, err := r.s.db.ListRepositories(ctx, r.s.org)
	if err != nil {
		return nil, internal(r.s.log, err)
	}
	out := &v1.ListRepositoriesResponse{Repositories: []*v1.Repository{}}
	for _, row := range rows {
		var d config.RepositoryDoc // Sealed secrets: only their presence matters.
		if err := json.Unmarshal(row.Spec, &d); err != nil {
			return nil, internal(r.s.log, err)
		}
		out.Repositories = append(out.Repositories, configpb.RepositoryFromDoc(d, false))
	}
	return connect.NewResponse(out), nil
}

func (r *repositoryService) PutRepository(ctx context.Context, req *connect.Request[v1.PutRepositoryRequest]) (*connect.Response[v1.PutRepositoryResponse], error) {
	in := req.Msg.Repository
	if in == nil {
		return nil, invalid(errors.New("the repository is missing"))
	}
	if err := checkName("repository", in.Name); err != nil {
		return nil, err
	}
	// Unset secrets keep their current value.
	doc := configpb.RepositoryToDoc(in)
	if req.Msg.CreateOnly {
		// Nothing to keep: an existing repository is refused below.
	} else if prev, err := r.s.db.GetRepository(ctx, dbq.GetRepositoryParams{OrgID: r.s.org, Name: in.Name}); err == nil {
		old, err := r.s.openRepository(prev.Spec)
		if err != nil {
			return nil, internal(r.s.log, err)
		}
		if in.Password == nil {
			doc.Password = old.Password
		}
		if in.SshKey == nil {
			doc.SSHKey = old.SSHKey
		}
		if doc.CommitStatus != nil && in.CommitStatus.Token == nil && old.CommitStatus != nil {
			doc.CommitStatus.Token = old.CommitStatus.Token
		}
	} else if !db.IsNotFound(err) {
		return nil, internal(r.s.log, err)
	}
	if err := config.ValidateRemote([]config.RepositoryDoc{doc}, nil); err != nil {
		return nil, invalid(err)
	}
	raw, _ := json.Marshal(r.s.sealRepository(doc))
	err := r.s.db.Tx(ctx, func(q *dbq.Queries) error {
		if req.Msg.CreateOnly {
			n, err := q.InsertRepository(ctx, dbq.InsertRepositoryParams{OrgID: r.s.org, Name: doc.Name, Url: doc.URL, Spec: raw})
			if err != nil {
				return err
			}
			if n == 0 {
				return errNameTaken
			}
		} else if _, err := q.UpsertRepository(ctx, dbq.UpsertRepositoryParams{OrgID: r.s.org, Name: doc.Name, Url: doc.URL, Spec: raw}); err != nil {
			return err
		}
		return r.s.configChangedForOrg(ctx, q)
	})
	if errors.Is(err, errNameTaken) {
		return nil, connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("there is already a repository named %q", doc.Name))
	}
	if db.IsUniqueViolation(err) {
		return nil, connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("another repository already has the URL %s", doc.URL))
	}
	if err != nil {
		return nil, internal(r.s.log, err)
	}
	r.s.log.Info("repository saved", "repository", doc.Name)
	return connect.NewResponse(&v1.PutRepositoryResponse{Repository: configpb.RepositoryFromDoc(doc, false)}), nil
}

func (r *repositoryService) DeleteRepository(ctx context.Context, req *connect.Request[v1.DeleteRepositoryRequest]) (*connect.Response[v1.DeleteRepositoryResponse], error) {
	repo, err := r.s.db.GetRepository(ctx, dbq.GetRepositoryParams{OrgID: r.s.org, Name: req.Msg.Name})
	if db.IsNotFound(err) {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("there is no repository named %q", req.Msg.Name))
	}
	if err != nil {
		return nil, internal(r.s.log, err)
	}
	apps, err := r.s.db.ListAllApplications(ctx, r.s.org)
	if err != nil {
		return nil, internal(r.s.log, err)
	}
	var users []string
	for _, a := range apps {
		var d config.ApplicationDoc
		if json.Unmarshal(a.Spec, &d) == nil && d.Repo == repo.Url {
			users = append(users, a.Name)
		}
	}
	if len(users) > 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("repository %q is used by %s; delete or change them first", req.Msg.Name, strings.Join(users, ", ")))
	}
	err = r.s.db.Tx(ctx, func(q *dbq.Queries) error {
		if _, err := q.DeleteRepository(ctx, dbq.DeleteRepositoryParams{OrgID: r.s.org, Name: req.Msg.Name}); err != nil {
			return err
		}
		return r.s.configChangedForOrg(ctx, q)
	})
	if err != nil {
		return nil, internal(r.s.log, err)
	}
	r.s.log.Info("repository deleted", "repository", req.Msg.Name)
	return connect.NewResponse(&v1.DeleteRepositoryResponse{}), nil
}

type applicationService struct{ s *Server }

func (a *applicationService) ListApplications(ctx context.Context, req *connect.Request[v1.ListApplicationsRequest]) (*connect.Response[v1.ListApplicationsResponse], error) {
	rows, err := a.s.db.ListAllApplications(ctx, a.s.org)
	if err != nil {
		return nil, internal(a.s.log, err)
	}
	out := &v1.ListApplicationsResponse{Applications: []*v1.Application{}}
	for _, row := range rows {
		if req.Msg.Cluster != "" && row.ClusterName != req.Msg.Cluster {
			continue
		}
		var d config.ApplicationDoc
		if err := json.Unmarshal(row.Spec, &d); err != nil {
			return nil, internal(a.s.log, err)
		}
		out.Applications = append(out.Applications, configpb.ApplicationFromDoc(d, row.ClusterName))
	}
	return connect.NewResponse(out), nil
}

func (a *applicationService) PutApplication(ctx context.Context, req *connect.Request[v1.PutApplicationRequest]) (*connect.Response[v1.PutApplicationResponse], error) {
	in := req.Msg.Application
	if in == nil {
		return nil, invalid(errors.New("the application is missing"))
	}
	if err := checkName("application", in.Name); err != nil {
		return nil, err
	}
	if in.Cluster == "" {
		return nil, invalid(errors.New("set the cluster that runs the application"))
	}
	cl, err := (&clusterService{s: a.s}).get(ctx, in.Cluster)
	if err != nil {
		return nil, err
	}
	doc := configpb.ApplicationToDoc(in)
	if err := config.ValidateRemote(nil, []config.ApplicationDoc{doc}); err != nil {
		return nil, invalid(err)
	}
	raw, _ := json.Marshal(doc)
	err = a.s.db.Tx(ctx, func(q *dbq.Queries) error {
		prev, err := q.GetApplication(ctx, dbq.GetApplicationParams{OrgID: a.s.org, Name: doc.Name})
		if err != nil && !db.IsNotFound(err) {
			return err
		}
		if req.Msg.CreateOnly {
			n, err := q.InsertApplication(ctx, dbq.InsertApplicationParams{OrgID: a.s.org, ClusterID: cl.ID, Name: doc.Name, Spec: raw})
			if err != nil {
				return err
			}
			if n == 0 {
				return errNameTaken
			}
		} else if _, err := q.UpsertApplication(ctx, dbq.UpsertApplicationParams{OrgID: a.s.org, ClusterID: cl.ID, Name: doc.Name, Spec: raw}); err != nil {
			return err
		}
		changed := []pgtype.UUID{cl.ID}
		if prev.ClusterID.Valid && prev.ClusterID != cl.ID {
			changed = append(changed, prev.ClusterID) // Moved: the old cluster drops it.
		}
		return a.s.configChanged(ctx, q, changed...)
	})
	if errors.Is(err, errNameTaken) {
		return nil, connect.NewError(connect.CodeAlreadyExists,
			fmt.Errorf("there is already an application named %q; names are unique across clusters", doc.Name))
	}
	if err != nil {
		return nil, internal(a.s.log, err)
	}
	a.s.log.Info("application saved", "application", doc.Name, "cluster", cl.Name)
	return connect.NewResponse(&v1.PutApplicationResponse{Application: configpb.ApplicationFromDoc(doc, cl.Name)}), nil
}

func (a *applicationService) DeleteApplication(ctx context.Context, req *connect.Request[v1.DeleteApplicationRequest]) (*connect.Response[v1.DeleteApplicationResponse], error) {
	err := a.s.db.Tx(ctx, func(q *dbq.Queries) error {
		cluster, err := q.DeleteApplication(ctx, dbq.DeleteApplicationParams{OrgID: a.s.org, Name: req.Msg.Name})
		if err != nil {
			return err
		}
		return a.s.configChanged(ctx, q, cluster)
	})
	if db.IsNotFound(err) {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("there is no application named %q", req.Msg.Name))
	}
	if err != nil {
		return nil, internal(a.s.log, err)
	}
	a.s.log.Info("application deleted", "application", req.Msg.Name)
	return connect.NewResponse(&v1.DeleteApplicationResponse{}), nil
}

// configChanged gives the clusters a new configuration version and tells
// every replica, once the transaction commits, to send it to their agents.
func (s *Server) configChanged(ctx context.Context, q *dbq.Queries, clusters ...pgtype.UUID) error {
	ids := make([]string, 0, len(clusters))
	for _, c := range clusters {
		if _, err := q.BumpClusterConfig(ctx, c); err != nil {
			return err
		}
		ids = append(ids, c.String())
	}
	return notifyConfig(ctx, q, ids)
}

func notifyConfig(ctx context.Context, q *dbq.Queries, clusters []string) error {
	raw, _ := json.Marshal(clusters)
	return q.NotifyConfig(ctx, string(raw))
}

func (s *Server) configChangedForOrg(ctx context.Context, q *dbq.Queries) error {
	clusters, err := q.BumpOrgConfig(ctx, s.org)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(clusters))
	for _, c := range clusters {
		ids = append(ids, c.String())
	}
	return notifyConfig(ctx, q, ids)
}

// snapshot is what the agent of a cluster deploys: its applications and
// the repositories they use, with their secrets.
func (s *Server) snapshot(ctx context.Context, cluster pgtype.UUID) (*v1.ConfigSnapshot, error) {
	version, err := s.db.GetClusterConfigVersion(ctx, cluster)
	if err != nil {
		return nil, err
	}
	apps, err := s.db.ListClusterApplications(ctx, cluster)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	snap := &v1.ConfigSnapshot{Version: version}
	for _, row := range apps {
		var d config.ApplicationDoc
		if err := json.Unmarshal(row.Spec, &d); err != nil {
			return nil, err
		}
		used[d.Repo] = true
		snap.Applications = append(snap.Applications, configpb.ApplicationFromDoc(d, ""))
	}
	repos, err := s.db.ListRepositories(ctx, s.org)
	if err != nil {
		return nil, err
	}
	for _, row := range repos {
		if !used[row.Url] {
			continue // An agent only receives the credentials it needs.
		}
		d, err := s.openRepository(row.Spec)
		if err != nil {
			return nil, err
		}
		snap.Repositories = append(snap.Repositories, configpb.RepositoryFromDoc(d, true))
	}
	return snap, nil
}
