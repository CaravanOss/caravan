package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/encoding/protojson"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/internal/controlplane/db/dbq"
)

// Commands and their results go through PostgreSQL's LISTEN/NOTIFY: the
// server replica that receives an API call is rarely the one holding the
// agent's connection.
const (
	commandsChannel = "caravan_agent_commands"
	resultsChannel  = "caravan_agent_results"
	// configChannel carries the IDs of clusters whose configuration
	// changed (see the NotifyConfig query).
	configChannel = "caravan_config"
)

const (
	// heartbeatInterval is how often agents send a heartbeat.
	heartbeatInterval = 15 * time.Second
	// onlineWindow is how recent a heartbeat must be for an agent to count
	// as connected.
	onlineWindow = 3 * heartbeatInterval
	// commandTimeout is how long an API call waits for the agent's answer.
	commandTimeout = 15 * time.Second
)

type commandNote struct {
	Cluster string          `json:"cluster"`
	Command json.RawMessage `json:"command"` // protojson of v1.Command
}

type resultNote struct {
	CommandID   string `json:"id"`
	Error       string `json:"error,omitempty"`
	OperationID string `json:"op,omitempty"`
}

// agentConn is one connected agent on this replica.
type agentConn struct {
	agentID string
	send    chan *v1.Command
	// config is signalled when the cluster's configuration changed.
	config chan struct{}
}

func (c *agentConn) configChanged() {
	select {
	case c.config <- struct{}{}:
	default: // Already pending.
	}
}

// hub routes commands to the agents connected to this replica, and results
// back to the API calls waiting for them.
type hub struct {
	s *Server

	mu      sync.Mutex
	conns   map[string][]*agentConn // by cluster ID, newest last
	waiters map[string]chan resultNote

	ready chan struct{} // closed once LISTEN is active
	once  sync.Once
}

func newHub(s *Server) *hub {
	return &hub{s: s, conns: map[string][]*agentConn{}, waiters: map[string]chan resultNote{}, ready: make(chan struct{})}
}

func (h *hub) add(cluster string, c *agentConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.conns[cluster] = append(h.conns[cluster], c)
}

func (h *hub) remove(cluster string, c *agentConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	list := h.conns[cluster]
	for i, x := range list {
		if x == c {
			h.conns[cluster] = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(h.conns[cluster]) == 0 {
		delete(h.conns, cluster)
	}
}

// listen follows the notifications until ctx is cancelled, reconnecting
// when the database connection is lost.
func (h *hub) listen(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		err := h.listenOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		h.s.log.Warn("lost the database notifications; agent commands wait until they are back", "error", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (h *hub) listenOnce(ctx context.Context) error {
	pooled, err := h.s.db.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// The connection stays in LISTEN mode: take it out of the pool for good.
	conn := pooled.Hijack()
	defer conn.Close(context.Background())
	for _, ch := range []string{commandsChannel, resultsChannel, configChannel} {
		if _, err := conn.Exec(ctx, "LISTEN "+ch); err != nil {
			return err
		}
	}
	h.once.Do(func() { close(h.ready) })
	// Changes made while LISTEN was down were missed: resend everything.
	h.mu.Lock()
	for _, list := range h.conns {
		for _, c := range list {
			c.configChanged()
		}
	}
	h.mu.Unlock()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		switch n.Channel {
		case commandsChannel:
			h.onCommand(n.Payload)
		case configChannel:
			var clusters []string
			if json.Unmarshal([]byte(n.Payload), &clusters) == nil {
				h.mu.Lock()
				for _, id := range clusters {
					for _, c := range h.conns[id] {
						c.configChanged()
					}
				}
				h.mu.Unlock()
			}
		case resultsChannel:
			var r resultNote
			if json.Unmarshal([]byte(n.Payload), &r) == nil {
				h.mu.Lock()
				w := h.waiters[r.CommandID]
				h.mu.Unlock()
				if w != nil {
					select {
					case w <- r:
					default:
					}
				}
			}
		}
	}
}

// onCommand hands a command to the newest agent of its cluster connected
// to this replica, if any.
func (h *hub) onCommand(payload string) {
	var note commandNote
	if json.Unmarshal([]byte(payload), &note) != nil {
		return
	}
	cmd := &v1.Command{}
	if protojson.Unmarshal(note.Command, cmd) != nil {
		return
	}
	h.mu.Lock()
	list := h.conns[note.Cluster]
	var c *agentConn
	if len(list) > 0 {
		c = list[len(list)-1]
	}
	h.mu.Unlock()
	if c == nil {
		return // Another replica has the agent.
	}
	select {
	case c.send <- cmd:
	default:
		h.publishResult(context.Background(), resultNote{CommandID: cmd.Id, Error: "the agent is busy; try again in a moment"})
	}
}

func (h *hub) publishResult(ctx context.Context, r resultNote) {
	raw, _ := json.Marshal(r)
	if _, err := h.s.db.Pool.Exec(ctx, "SELECT pg_notify($1, $2)", resultsChannel, string(raw)); err != nil {
		h.s.log.Warn("cannot publish a command result", "error", err)
	}
}

// dispatch sends a command to the agent of a cluster and waits for its
// answer.
func (h *hub) dispatch(ctx context.Context, cluster pgtype.UUID, clusterName string, cmd *v1.Command) (resultNote, error) {
	if !h.online(ctx, cluster) {
		return resultNote{}, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("no agent of cluster %q is connected; check that it runs and was enrolled with \"caravan agent join\"", clusterName))
	}
	select {
	case <-h.ready:
	case <-ctx.Done():
		return resultNote{}, ctx.Err()
	}
	cmd.Id = newUUID()
	w := make(chan resultNote, 1)
	h.mu.Lock()
	h.waiters[cmd.Id] = w
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.waiters, cmd.Id)
		h.mu.Unlock()
	}()

	raw, err := protojson.Marshal(cmd)
	if err != nil {
		return resultNote{}, err
	}
	note, _ := json.Marshal(commandNote{Cluster: cluster.String(), Command: raw})
	if _, err := h.s.db.Pool.Exec(ctx, "SELECT pg_notify($1, $2)", commandsChannel, string(note)); err != nil {
		return resultNote{}, err
	}
	timer := time.NewTimer(commandTimeout)
	defer timer.Stop()
	select {
	case r := <-w:
		if r.Error != "" {
			return r, connect.NewError(connect.CodeFailedPrecondition, errors.New(r.Error))
		}
		return r, nil
	case <-timer.C:
		return resultNote{}, connect.NewError(connect.CodeDeadlineExceeded,
			fmt.Errorf("the agent of cluster %q did not answer within %s", clusterName, commandTimeout))
	case <-ctx.Done():
		return resultNote{}, ctx.Err()
	}
}

// online reports whether an agent of the cluster sent a heartbeat recently.
func (h *hub) online(ctx context.Context, cluster pgtype.UUID) bool {
	ok, err := h.s.db.ClusterHasOnlineAgent(ctx, dbq.ClusterHasOnlineAgentParams{ClusterID: cluster, Seconds: onlineWindow.Seconds()})
	return err == nil && ok
}
