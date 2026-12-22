package agentlink

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/gen/caravan/v1/caravanv1connect"
	"github.com/CaravanOss/caravan/internal/controlplane/pki"
	"github.com/CaravanOss/caravan/internal/reconcile"
)

// Controller is what the control plane can do with the agent's
// applications.
type Controller interface {
	List() []reconcile.Application
	Refresh(name string) error
	Sync(name string, req reconcile.SyncRequest) (string, error)
}

const (
	heartbeatInterval = 15 * time.Second
	// statusInterval is how often the statuses are compared with the last
	// ones sent; they are sent again only when they changed, or every
	// statusRefresh.
	statusInterval = 3 * time.Second
	statusRefresh  = 2 * time.Minute
	// renewBefore is how long before expiry the certificate is renewed.
	renewBefore = 10 * 24 * time.Hour
)

// Client keeps an enrolled agent connected to the control plane.
type Client struct {
	DataDir  string
	Hostname string
	Version  string
	// Controller returns the agent's controller, or nil while it is not
	// running.
	Controller func() Controller
	// Apply puts to work the applications and repositories the control
	// plane gives. The last ones applied are kept in the data directory,
	// so the agent deploys them at start even when the control plane is
	// unreachable.
	Apply  func(*v1.ConfigSnapshot) error
	Logger *slog.Logger

	// HeartbeatInterval and StatusInterval override the defaults (15 s and
	// 3 s), for tests.
	HeartbeatInterval time.Duration
	StatusInterval    time.Duration

	applied int64 // version of the configuration applied
}

// Run connects to the control plane and keeps reconnecting until ctx is
// cancelled.
func (c *Client) Run(ctx context.Context) {
	c.applyCached()
	backoff := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			backoff = time.Second
		}
		if errors.Is(err, errRenewed) {
			continue
		}
		c.Logger.Warn("not connected to the control plane", "error", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

// errRenewed ends a session so the next one uses the new certificate.
var errRenewed = errors.New("certificate renewed")

func (c *Client) interval(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

func (c *Client) client() (caravanv1connect.AgentServiceClient, Identity, error) {
	if err := finishRenewal(filepath.Join(c.DataDir, dirName)); err != nil {
		return nil, Identity{}, err
	}
	id, err := Load(c.DataDir)
	if err != nil {
		return nil, id, err
	}
	gw, err := url.Parse(id.Gateway)
	if err != nil {
		return nil, id, err
	}
	tlsCfg, err := TLSConfig(c.DataDir, gw.Hostname())
	if err != nil {
		return nil, id, err
	}
	httpc := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsCfg, ForceAttemptHTTP2: true}}
	return caravanv1connect.NewAgentServiceClient(httpc, id.Gateway), id, nil
}

// session runs one connection.
func (c *Client) session(ctx context.Context) error {
	if err := c.renewIfDue(ctx); err != nil {
		c.Logger.Warn("cannot renew the agent certificate", "error", err)
	}
	cl, id, err := c.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream := cl.Connect(ctx)
	defer stream.CloseRequest()

	out := make(chan *v1.ConnectRequest, 8)
	sendDone := make(chan error, 1)
	go func() {
		for {
			select {
			case <-ctx.Done():
				sendDone <- ctx.Err()
				return
			case m := <-out:
				if err := stream.Send(m); err != nil {
					sendDone <- err
					cancel()
					return
				}
			}
		}
	}()
	send := func(m *v1.ConnectRequest) {
		select {
		case out <- m:
		case <-ctx.Done():
		}
	}
	send(&v1.ConnectRequest{Message: &v1.ConnectRequest_Hello{Hello: &v1.Hello{Hostname: c.Hostname, Version: c.Version}}})

	recvDone := make(chan error, 1)
	go func() {
		for {
			msg, err := stream.Receive()
			if err != nil {
				recvDone <- err
				cancel()
				return
			}
			switch {
			case msg.GetWelcome() != nil:
				c.Logger.Info("connected to the control plane", "gateway", id.Gateway, "cluster", msg.GetWelcome().ClusterName)
			case msg.GetConfig() != nil:
				send(&v1.ConnectRequest{Message: &v1.ConnectRequest_ConfigApplied{ConfigApplied: c.applyConfig(msg.GetConfig())}})
			case msg.GetCommand() != nil:
				send(&v1.ConnectRequest{Message: &v1.ConnectRequest_Result{Result: c.run(msg.GetCommand())}})
			}
		}
	}()

	heartbeat := time.NewTicker(c.interval(c.HeartbeatInterval, heartbeatInterval))
	defer heartbeat.Stop()
	status := time.NewTicker(c.interval(c.StatusInterval, statusInterval))
	defer status.Stop()
	renew := time.NewTicker(time.Hour)
	defer renew.Stop()
	var last *v1.ApplicationStatuses
	var lastSent time.Time
	report := func() {
		cur := c.statuses()
		if cur == nil || (proto.Equal(cur, last) && time.Since(lastSent) < statusRefresh) {
			return
		}
		send(&v1.ConnectRequest{Message: &v1.ConnectRequest_Statuses{Statuses: cur}})
		last, lastSent = cur, time.Now()
	}
	report()
	for {
		select {
		case <-ctx.Done():
			select {
			case err := <-recvDone:
				return describe(err)
			default:
				return ctx.Err()
			}
		case <-heartbeat.C:
			send(&v1.ConnectRequest{Message: &v1.ConnectRequest_Heartbeat{Heartbeat: &v1.Heartbeat{}}})
		case <-status.C:
			report()
		case <-renew.C:
			if due, _ := c.renewDue(); due {
				return errRenewed
			}
		}
	}
}

// describe turns stream errors into advice.
func describe(err error) error {
	var cerr *connect.Error
	if errors.As(err, &cerr) && (cerr.Code() == connect.CodePermissionDenied || cerr.Code() == connect.CodeUnauthenticated) {
		return errors.New(cerr.Message())
	}
	return err
}

// statuses summarizes the applications for the control plane.
func (c *Client) statuses() *v1.ApplicationStatuses {
	ctrl := c.Controller()
	if ctrl == nil {
		return nil
	}
	out := &v1.ApplicationStatuses{}
	for _, a := range ctrl.List() {
		s := &v1.ApplicationStatus{
			Name: a.Name, Project: a.Project, Namespace: a.Destination.Namespace,
			SyncStatus: string(a.Sync.Status), HealthStatus: string(a.Health.Status), HealthMessage: a.Health.Message,
			AutoSync: a.Policy.AutoSync,
		}
		if t := a.Sync.Target; t != nil {
			s.TargetRevision, s.RevisionMessage = t.SHA, firstLine(t.Message)
		}
		if d := a.Sync.Deployed; d != nil {
			s.DeployedRevision = d.SHA
		}
		if op := a.Operation; op != nil {
			s.OperationPhase, s.OperationMessage = string(op.Phase), op.Message
			s.Operation = operation(op)
		}
		out.Applications = append(out.Applications, s)
	}
	return out
}

func operation(op *reconcile.Operation) *v1.Operation {
	out := &v1.Operation{
		Id: op.ID, Kind: op.Kind, Phase: string(op.Phase), Message: op.Message, DryRun: op.DryRun,
		InitiatedBy: op.InitiatedBy, StartedAt: timestamppb.New(op.StartedAt),
	}
	if op.FinishedAt != nil {
		out.FinishedAt = timestamppb.New(*op.FinishedAt)
	}
	for _, s := range op.Steps {
		out.Steps = append(out.Steps, &v1.OperationStep{
			Resource: s.Resource, Action: s.Action, Phase: string(s.Phase), Message: s.Message, Time: timestamppb.New(s.Time),
		})
	}
	return out
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' {
			return s[:i]
		}
	}
	return s
}

// run executes a command.
func (c *Client) run(cmd *v1.Command) *v1.CommandResult {
	res := &v1.CommandResult{CommandId: cmd.Id}
	ctrl := c.Controller()
	if ctrl == nil {
		res.Error = "the agent cannot reach Nomad yet; check its logs"
		return res
	}
	by := "control plane"
	if cmd.InitiatedBy != "" {
		by = cmd.InitiatedBy
	}
	var err error
	what, app := "", ""
	switch a := cmd.Action.(type) {
	case *v1.Command_Refresh:
		what, app = "refresh", a.Refresh.Application
		err = ctrl.Refresh(app)
	case *v1.Command_Sync:
		what, app = "sync", a.Sync.Application
		res.OperationId, err = ctrl.Sync(app, reconcile.SyncRequest{
			DryRun: a.Sync.DryRun, Prune: a.Sync.Prune, ConfirmPrune: a.Sync.ConfirmPrune, Revision: a.Sync.Revision, InitiatedBy: by,
		})
	default:
		err = errors.New("this agent does not know this command; upgrade it")
	}
	if err != nil {
		c.Logger.Warn("refused a command from the control plane", "command", what, "app", app, "error", err)
	} else {
		c.Logger.Info("command from the control plane", "command", what, "app", app, "operation", res.OperationId)
	}
	switch {
	case errors.Is(err, reconcile.ErrNotFound):
		res.Error = "this cluster's agent has no application with this name"
	case err != nil:
		res.Error = err.Error()
	}
	return res
}

func (c *Client) certificate() (*x509.Certificate, error) {
	raw, err := os.ReadFile(filepath.Join(c.DataDir, dirName, certFile))
	if err != nil {
		return nil, err
	}
	return pki.ParseCertificate(raw)
}

func (c *Client) renewDue() (bool, error) {
	cert, err := c.certificate()
	if err != nil {
		return false, err
	}
	return time.Until(cert.NotAfter) < renewBefore, nil
}

// renewIfDue renews the certificate when it expires soon.
func (c *Client) renewIfDue(ctx context.Context) error {
	due, err := c.renewDue()
	if err != nil || !due {
		return err
	}
	cert, _ := c.certificate()
	if time.Now().After(cert.NotAfter) {
		return fmt.Errorf("the agent certificate expired on %s; enrol the agent again with \"caravan agent join --force\"", cert.NotAfter.Format(time.DateOnly))
	}
	return c.Renew(ctx)
}

// Renew asks the control plane for a new certificate, for a new key.
func (c *Client) Renew(ctx context.Context) error {
	cl, _, err := c.client()
	if err != nil {
		return err
	}
	keyPEM, csrPEM, err := pki.NewKeyAndCSR(c.Hostname)
	if err != nil {
		return err
	}
	resp, err := cl.RenewCertificate(ctx, connect.NewRequest(&v1.RenewCertificateRequest{Csr: csrPEM}))
	if err != nil {
		return describe(err)
	}
	dir := filepath.Join(c.DataDir, dirName)
	// Both files are written next to the current ones, then swapped. If the
	// agent stops in between, finishRenewal completes the swap at the next
	// start, so the key and its certificate always match.
	if err := writeFile(filepath.Join(dir, caFile), resp.Msg.CaCertificate); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, keyFile+".new"), keyPEM); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, certFile+".new"), resp.Msg.Certificate); err != nil {
		return err
	}
	if err := finishRenewal(dir); err != nil {
		return err
	}
	c.Logger.Info("renewed the agent certificate")
	return nil
}

// finishRenewal swaps in a renewed key and certificate when both were
// written.
func finishRenewal(dir string) error {
	newKey, newCert := filepath.Join(dir, keyFile+".new"), filepath.Join(dir, certFile+".new")
	if _, err := os.Stat(newCert); err != nil {
		_ = os.Remove(newKey) // An incomplete renewal: keep the current pair.
		return nil
	}
	if _, err := os.Stat(newKey); err == nil {
		if err := os.Rename(newKey, filepath.Join(dir, keyFile)); err != nil {
			return err
		}
	}
	return os.Rename(newCert, filepath.Join(dir, certFile))
}
