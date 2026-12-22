package controlplane

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/encoding/protojson"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/internal/controlplane/db"
	"github.com/CaravanOss/caravan/internal/controlplane/db/dbq"
	"github.com/CaravanOss/caravan/internal/controlplane/pki"
)

type identityKey struct{}

// withPeerIdentity puts the identity of the client certificate, already
// verified against the CA by TLS, in the request context.
func withPeerIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
			if id, err := pki.IdentityFrom(r.TLS.PeerCertificates[0]); err == nil {
				r = r.WithContext(context.WithValue(r.Context(), identityKey{}, id))
			}
		}
		next.ServeHTTP(w, r)
	})
}

// agentFrom returns the agent calling, checking that it is still enrolled:
// deleting a cluster deletes its agents, which revokes their certificates.
func (s *Server) agentFrom(ctx context.Context) (dbq.Agent, error) {
	id, ok := ctx.Value(identityKey{}).(pki.AgentIdentity)
	if !ok {
		return dbq.Agent{}, connect.NewError(connect.CodeUnauthenticated, errors.New("this call needs the agent's client certificate; enrol the agent with \"caravan agent join\""))
	}
	var agentID, org, cluster pgtype.UUID
	if agentID.Scan(id.Agent) != nil || org.Scan(id.Org) != nil || cluster.Scan(id.Cluster) != nil {
		return dbq.Agent{}, connect.NewError(connect.CodeUnauthenticated, errors.New("the agent certificate is malformed"))
	}
	a, err := s.db.GetAgent(ctx, dbq.GetAgentParams{ID: agentID, OrgID: org, ClusterID: cluster})
	if db.IsNotFound(err) {
		return a, connect.NewError(connect.CodePermissionDenied,
			errors.New("this agent is no longer enrolled (its cluster may have been deleted); enrol it again with \"caravan agent join --force\""))
	}
	if err != nil {
		return a, internal(s.log, err)
	}
	return a, nil
}

func (a *agentService) RenewCertificate(ctx context.Context, req *connect.Request[v1.RenewCertificateRequest]) (*connect.Response[v1.RenewCertificateResponse], error) {
	ag, err := a.s.agentFrom(ctx)
	if err != nil {
		return nil, err
	}
	id := pki.AgentIdentity{Org: ag.OrgID.String(), Cluster: ag.ClusterID.String(), Agent: ag.ID.String()}
	certPEM, cert, err := a.s.ca.SignAgent(req.Msg.Csr, id, pki.AgentCertificateTTL)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := a.s.db.RenewAgentCertificate(ctx, dbq.RenewAgentCertificateParams{
		ID: ag.ID, CertificateSerial: cert.SerialNumber.Text(16),
		CertificateExpiresAt: pgtype.Timestamptz{Time: cert.NotAfter, Valid: true},
	}); err != nil {
		return nil, internal(a.s.log, err)
	}
	a.s.log.Info("agent certificate renewed", "agent", id.Agent, "expires", cert.NotAfter)
	return connect.NewResponse(&v1.RenewCertificateResponse{Certificate: certPEM, CaCertificate: a.s.ca.CertPEM}), nil
}

func (a *agentService) Connect(ctx context.Context, stream *connect.BidiStream[v1.ConnectRequest, v1.ConnectResponse]) error {
	ag, err := a.s.agentFrom(ctx)
	if err != nil {
		return err
	}
	first, err := stream.Receive()
	if err != nil {
		return err
	}
	hello := first.GetHello()
	if hello == nil {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("the first message must be a hello"))
	}
	if err := a.s.db.TouchAgent(ctx, dbq.TouchAgentParams{ID: ag.ID, Hostname: hello.Hostname, Version: hello.Version}); err != nil {
		return internal(a.s.log, err)
	}
	cl, err := a.s.db.GetClusterByID(ctx, ag.ClusterID)
	if err != nil {
		return internal(a.s.log, err)
	}
	if err := stream.Send(&v1.ConnectResponse{Message: &v1.ConnectResponse_Welcome{Welcome: &v1.Welcome{ClusterName: cl.Name}}}); err != nil {
		return nil
	}
	cluster := ag.ClusterID.String()
	conn := &agentConn{agentID: ag.ID.String(), send: make(chan *v1.Command, 16), config: make(chan struct{}, 1)}
	conn.configChanged() // The agent gets its configuration first.
	a.s.hub.add(cluster, conn)
	defer a.s.hub.remove(cluster, conn)
	defer func() {
		if err := a.s.db.MarkAgentDisconnected(context.WithoutCancel(ctx), ag.ID); err != nil {
			a.s.log.Warn("cannot record a disconnection", "error", err)
		}
	}()
	log := a.s.log.With("agent", conn.agentID, "cluster", cluster)
	log.Info("agent connected", "hostname", hello.Hostname, "version", hello.Version)
	defer log.Info("agent disconnected")

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sendErr := make(chan error, 1)
	go func() {
		for {
			select {
			case <-ctx.Done():
				sendErr <- nil
				return
			case <-conn.config:
				snap, err := a.s.snapshot(ctx, ag.ClusterID)
				if err != nil {
					if ctx.Err() == nil {
						log.Error("cannot build the configuration", "error", err)
					}
					sendErr <- err
					return
				}
				if err := stream.Send(&v1.ConnectResponse{Message: &v1.ConnectResponse_Config{Config: snap}}); err != nil {
					sendErr <- err
					return
				}
			case cmd := <-conn.send:
				if err := stream.Send(&v1.ConnectResponse{Message: &v1.ConnectResponse_Command{Command: cmd}}); err != nil {
					sendErr <- err
					return
				}
			}
		}
	}()

	for {
		msg, err := stream.Receive()
		if err != nil {
			// The agent went away or the server stops: the agent
			// reconnects by itself.
			cancel()
			<-sendErr
			return nil
		}
		switch m := msg.Message.(type) {
		case *v1.ConnectRequest_Heartbeat:
			if err := a.s.db.SeenAgent(ctx, ag.ID); err != nil {
				log.Warn("cannot record a heartbeat", "error", err)
			}
		case *v1.ConnectRequest_Statuses:
			if err := a.s.saveStatuses(ctx, ag, m.Statuses.Applications); err != nil {
				log.Warn("cannot save the application statuses", "error", err)
			}
		case *v1.ConnectRequest_ConfigApplied:
			if m.ConfigApplied.Error != "" {
				log.Warn("the agent refused its configuration", "version", m.ConfigApplied.Version, "error", m.ConfigApplied.Error)
			}
			if err := a.s.db.SetAgentConfig(ctx, dbq.SetAgentConfigParams{ID: ag.ID, ConfigVersion: m.ConfigApplied.Version, ConfigError: m.ConfigApplied.Error}); err != nil {
				log.Warn("cannot record the configuration of the agent", "error", err)
			}
		case *v1.ConnectRequest_Result:
			a.s.hub.publishResult(ctx, resultNote{CommandID: m.Result.CommandId, Error: m.Result.Error, OperationID: m.Result.OperationId})
		}
	}
}

// saveStatuses replaces the statuses of the agent's cluster.
func (s *Server) saveStatuses(ctx context.Context, ag dbq.Agent, apps []*v1.ApplicationStatus) error {
	return s.db.Tx(ctx, func(q *dbq.Queries) error {
		names := make([]string, 0, len(apps))
		for _, a := range apps {
			names = append(names, a.Name)
			var op []byte // Agents from before operations were reported send none.
			if a.Operation != nil {
				var err error
				if op, err = protojson.Marshal(a.Operation); err != nil {
					return err
				}
			}
			if err := q.UpsertApplicationStatus(ctx, dbq.UpsertApplicationStatusParams{
				OrgID: ag.OrgID, ClusterID: ag.ClusterID, Name: a.Name, Project: a.Project, Namespace: a.Namespace,
				SyncStatus: a.SyncStatus, HealthStatus: a.HealthStatus, HealthMessage: a.HealthMessage,
				TargetRevision: a.TargetRevision, DeployedRevision: a.DeployedRevision, RevisionMessage: a.RevisionMessage,
				AutoSync: a.AutoSync, OperationPhase: a.OperationPhase, OperationMessage: a.OperationMessage, Operation: op,
			}); err != nil {
				return err
			}
		}
		if err := q.DeleteApplicationStatusExcept(ctx, dbq.DeleteApplicationStatusExceptParams{ClusterID: ag.ClusterID, Names: names}); err != nil {
			return err
		}
		return q.SeenAgent(ctx, ag.ID)
	})
}
