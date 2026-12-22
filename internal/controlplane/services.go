package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/internal/controlplane/db"
	"github.com/CaravanOss/caravan/internal/controlplane/db/dbq"
	"github.com/CaravanOss/caravan/internal/controlplane/pki"
)

var nameRE = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

func checkName(kind, name string) error {
	if !nameRE.MatchString(name) {
		return connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("%q is not a valid %s name: use up to 63 lower-case letters, digits and dashes, starting and ending with a letter or a digit", name, kind))
	}
	return nil
}

const (
	defaultTokenTTL = time.Hour
	maxTokenTTL     = 7 * 24 * time.Hour
)

type clusterService struct{ s *Server }

func (c *clusterService) ListClusters(ctx context.Context, _ *connect.Request[v1.ListClustersRequest]) (*connect.Response[v1.ListClustersResponse], error) {
	rows, err := c.s.db.ListClusters(ctx, c.s.org)
	if err != nil {
		return nil, internal(c.s.log, err)
	}
	agents, err := c.agentsByCluster(ctx)
	if err != nil {
		return nil, internal(c.s.log, err)
	}
	out := &v1.ListClustersResponse{Clusters: make([]*v1.Cluster, 0, len(rows))}
	for _, r := range rows {
		out.Clusters = append(out.Clusters, toCluster(r, agents[r.ID]))
	}
	return connect.NewResponse(out), nil
}

func (c *clusterService) GetCluster(ctx context.Context, req *connect.Request[v1.GetClusterRequest]) (*connect.Response[v1.GetClusterResponse], error) {
	r, err := c.get(ctx, req.Msg.Name)
	if err != nil {
		return nil, err
	}
	agents, err := c.agentsByCluster(ctx)
	if err != nil {
		return nil, internal(c.s.log, err)
	}
	return connect.NewResponse(&v1.GetClusterResponse{Cluster: toCluster(r, agents[r.ID])}), nil
}

func (c *clusterService) CreateCluster(ctx context.Context, req *connect.Request[v1.CreateClusterRequest]) (*connect.Response[v1.CreateClusterResponse], error) {
	if err := checkName("cluster", req.Msg.Name); err != nil {
		return nil, err
	}
	labels := req.Msg.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	raw, _ := json.Marshal(labels)
	r, err := c.s.db.CreateCluster(ctx, dbq.CreateClusterParams{OrgID: c.s.org, Name: req.Msg.Name, Labels: raw})
	if db.IsUniqueViolation(err) {
		return nil, connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("a cluster named %q already exists", req.Msg.Name))
	}
	if err != nil {
		return nil, internal(c.s.log, err)
	}
	c.s.log.Info("cluster created", "cluster", r.Name)
	return connect.NewResponse(&v1.CreateClusterResponse{Cluster: toCluster(r, nil)}), nil
}

func (c *clusterService) DeleteCluster(ctx context.Context, req *connect.Request[v1.DeleteClusterRequest]) (*connect.Response[v1.DeleteClusterResponse], error) {
	n, err := c.s.db.DeleteCluster(ctx, dbq.DeleteClusterParams{OrgID: c.s.org, Name: req.Msg.Name})
	if err != nil {
		return nil, internal(c.s.log, err)
	}
	if n == 0 {
		return nil, notFound(req.Msg.Name)
	}
	c.s.log.Info("cluster deleted", "cluster", req.Msg.Name)
	return connect.NewResponse(&v1.DeleteClusterResponse{}), nil
}

func (c *clusterService) CreateEnrollmentToken(ctx context.Context, req *connect.Request[v1.CreateEnrollmentTokenRequest]) (*connect.Response[v1.CreateEnrollmentTokenResponse], error) {
	cl, err := c.get(ctx, req.Msg.Cluster)
	if err != nil {
		return nil, err
	}
	ttl := time.Duration(req.Msg.TtlSeconds) * time.Second
	switch {
	case ttl == 0:
		ttl = defaultTokenTTL
	case ttl < time.Minute || ttl > maxTokenTTL:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a token must be valid between one minute and seven days"))
	}
	secret := newSecret()
	expires := time.Now().Add(ttl)
	if _, err := c.s.db.CreateEnrollmentToken(ctx, dbq.CreateEnrollmentTokenParams{
		OrgID: c.s.org, ClusterID: cl.ID, TokenHash: hashSecret(secret),
		ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
	}); err != nil {
		return nil, internal(c.s.log, err)
	}
	token := EnrollmentToken{Gateway: c.s.opts.GatewayURL, CA: c.s.ca.Fingerprint(), Secret: secret}
	return connect.NewResponse(&v1.CreateEnrollmentTokenResponse{Token: token.Encode(), ExpiresAt: timestamppb.New(expires)}), nil
}

func (c *clusterService) get(ctx context.Context, name string) (dbq.Cluster, error) {
	r, err := c.s.db.GetClusterByName(ctx, dbq.GetClusterByNameParams{OrgID: c.s.org, Name: name})
	if db.IsNotFound(err) {
		return r, notFound(name)
	}
	if err != nil {
		return r, internal(c.s.log, err)
	}
	return r, nil
}

func (c *clusterService) agentsByCluster(ctx context.Context) (map[pgtype.UUID][]dbq.Agent, error) {
	rows, err := c.s.db.ListAgents(ctx, c.s.org)
	if err != nil {
		return nil, err
	}
	out := map[pgtype.UUID][]dbq.Agent{}
	for _, a := range rows {
		out[a.ClusterID] = append(out[a.ClusterID], a)
	}
	return out, nil
}

func (c *clusterService) ListApplicationStatuses(ctx context.Context, req *connect.Request[v1.ListApplicationStatusesRequest]) (*connect.Response[v1.ListApplicationStatusesResponse], error) {
	params := dbq.ListApplicationStatusParams{OrgID: c.s.org}
	if req.Msg.Cluster != "" {
		cl, err := c.get(ctx, req.Msg.Cluster)
		if err != nil {
			return nil, err
		}
		params.ClusterID = cl.ID
	}
	one := req.Msg.Application != ""
	params.Name = pgtype.Text{String: req.Msg.Application, Valid: one}
	rows, err := c.s.db.ListApplicationStatus(ctx, params)
	if err != nil {
		return nil, internal(c.s.log, err)
	}
	out := &v1.ListApplicationStatusesResponse{Applications: make([]*v1.ApplicationStatus, 0, len(rows))}
	for _, r := range rows {
		s := &v1.ApplicationStatus{
			Name: r.Name, Project: r.Project, Namespace: r.Namespace, SyncStatus: r.SyncStatus,
			HealthStatus: r.HealthStatus, HealthMessage: r.HealthMessage, TargetRevision: r.TargetRevision,
			DeployedRevision: r.DeployedRevision, RevisionMessage: r.RevisionMessage, AutoSync: r.AutoSync,
			OperationPhase: r.OperationPhase, OperationMessage: r.OperationMessage, ReportedAt: ts(r.ReportedAt),
			Cluster: r.ClusterName,
		}
		if one && len(r.Operation) > 0 {
			op := &v1.Operation{}
			if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(r.Operation, op); err != nil {
				return nil, internal(c.s.log, err)
			}
			s.Operation = op
		}
		out.Applications = append(out.Applications, s)
	}
	return connect.NewResponse(out), nil
}

func (c *clusterService) RefreshApplication(ctx context.Context, req *connect.Request[v1.RefreshApplicationRequest]) (*connect.Response[v1.RefreshApplicationResponse], error) {
	cl, err := c.get(ctx, req.Msg.Cluster)
	if err != nil {
		return nil, err
	}
	cmd := &v1.Command{InitiatedBy: "control plane", Action: &v1.Command_Refresh{Refresh: &v1.RefreshCommand{Application: req.Msg.Application}}}
	if _, err := c.s.hub.dispatch(ctx, cl.ID, cl.Name, cmd); err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1.RefreshApplicationResponse{}), nil
}

func (c *clusterService) SyncApplication(ctx context.Context, req *connect.Request[v1.SyncApplicationRequest]) (*connect.Response[v1.SyncApplicationResponse], error) {
	cl, err := c.get(ctx, req.Msg.Cluster)
	if err != nil {
		return nil, err
	}
	cmd := &v1.Command{InitiatedBy: "control plane", Action: &v1.Command_Sync{Sync: &v1.SyncCommand{
		Application: req.Msg.Application, DryRun: req.Msg.DryRun, Prune: req.Msg.Prune, ConfirmPrune: req.Msg.ConfirmPrune, Revision: req.Msg.Revision,
	}}}
	r, err := c.s.hub.dispatch(ctx, cl.ID, cl.Name, cmd)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1.SyncApplicationResponse{OperationId: r.OperationID}), nil
}

func notFound(name string) error {
	return connect.NewError(connect.CodeNotFound, fmt.Errorf("there is no cluster named %q", name))
}

func ts(t pgtype.Timestamptz) *timestamppb.Timestamp {
	if !t.Valid {
		return nil
	}
	return timestamppb.New(t.Time)
}

func toCluster(r dbq.Cluster, agents []dbq.Agent) *v1.Cluster {
	c := &v1.Cluster{Id: r.ID.String(), Name: r.Name, CreatedAt: ts(r.CreatedAt), Labels: map[string]string{}, ConfigVersion: r.ConfigVersion}
	_ = json.Unmarshal(r.Labels, &c.Labels)
	for _, a := range agents {
		c.Agents = append(c.Agents, &v1.Agent{
			Id: a.ID.String(), Hostname: a.Hostname, Version: a.Version,
			EnrolledAt: ts(a.EnrolledAt), CertificateExpiresAt: ts(a.CertificateExpiresAt), LastSeenAt: ts(a.LastSeenAt),
			Connected: a.LastSeenAt.Valid && time.Since(a.LastSeenAt.Time) < onlineWindow &&
				(!a.DisconnectedAt.Valid || a.DisconnectedAt.Time.Before(a.LastSeenAt.Time)),
			ConfigVersion: a.ConfigVersion, ConfigError: a.ConfigError,
		})
	}
	return c
}

type agentService struct{ s *Server }

func (a *agentService) Enroll(ctx context.Context, req *connect.Request[v1.EnrollRequest]) (*connect.Response[v1.EnrollResponse], error) {
	invalid := connect.NewError(connect.CodePermissionDenied,
		errors.New("the enrollment token is not valid: it was already used, it expired, or its cluster was deleted; create a new one with \"caravan cluster token <cluster>\""))
	if req.Msg.Token == "" {
		return nil, invalid
	}
	var (
		resp    *v1.EnrollResponse
		agentID pgtype.UUID
	)
	if err := agentID.Scan(newUUID()); err != nil {
		return nil, internal(a.s.log, err)
	}
	err := a.s.db.Tx(ctx, func(q *dbq.Queries) error {
		tok, err := q.ClaimEnrollmentToken(ctx, hashSecret(req.Msg.Token))
		if db.IsNotFound(err) {
			return invalid
		}
		if err != nil {
			return err
		}
		cl, err := q.GetClusterByID(ctx, tok.ClusterID)
		if err != nil {
			return err
		}
		id := pki.AgentIdentity{Org: tok.OrgID.String(), Cluster: cl.ID.String(), Agent: agentID.String()}
		certPEM, cert, err := a.s.ca.SignAgent(req.Msg.Csr, id, pki.AgentCertificateTTL)
		if err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err)
		}
		if _, err := q.CreateAgent(ctx, dbq.CreateAgentParams{
			ID: agentID, OrgID: tok.OrgID, ClusterID: cl.ID, Hostname: req.Msg.Hostname, Version: req.Msg.Version,
			CertificateSerial:    cert.SerialNumber.Text(16),
			CertificateExpiresAt: pgtype.Timestamptz{Time: cert.NotAfter, Valid: true},
		}); err != nil {
			return err
		}
		if err := q.SetEnrollmentTokenAgent(ctx, dbq.SetEnrollmentTokenAgentParams{ID: tok.ID, AgentID: agentID}); err != nil {
			return err
		}
		resp = &v1.EnrollResponse{
			AgentId: agentID.String(), ClusterId: cl.ID.String(), ClusterName: cl.Name,
			Certificate: certPEM, CaCertificate: a.s.ca.CertPEM,
		}
		return nil
	})
	var cerr *connect.Error
	if errors.As(err, &cerr) {
		// A rejected request must not use up the token: the transaction
		// was rolled back.
		return nil, cerr
	}
	if err != nil {
		return nil, internal(a.s.log, err)
	}
	a.s.log.Info("agent enrolled", "cluster", resp.ClusterName, "agent", resp.AgentId, "hostname", req.Msg.Hostname)
	return connect.NewResponse(resp), nil
}
