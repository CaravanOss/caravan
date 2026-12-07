package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/hashicorp/nomad/api"

	"github.com/CaravanOss/caravan/internal/reconcile"
)

// Inspector is implemented by controllers that can look inside jobs.
type Inspector interface {
	JobSpec(app, namespace, job string) (reconcile.JobSpec, error)
	JobAllocations(ctx context.Context, app, namespace, job string) ([]*api.Allocation, error)
	Allocation(ctx context.Context, app, namespace, id string) (*api.Allocation, error)
	Logs(ctx context.Context, app, namespace, allocID, task, logType string, follow bool, tail int64) (io.ReadCloser, error)
	Stats(ctx context.Context, app, namespace, allocID string) (*api.AllocResourceUsage, error)
	Exec(ctx context.Context, app, namespace, allocID, task string, command []string,
		stdin io.Reader, stdout, stderr io.Writer, size <-chan api.TerminalSize) (int, error)
}

func (s *Server) inspectRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/applications/{name}/jobs/{namespace}/{job}/spec", s.withInspector(s.jobSpec))
	mux.HandleFunc("GET /api/v1/applications/{name}/jobs/{namespace}/{job}/allocations", s.withInspector(s.jobAllocations))
	mux.HandleFunc("GET /api/v1/applications/{name}/allocations/{namespace}/{alloc}/stats", s.withInspector(s.allocStats))
	mux.HandleFunc("GET /api/v1/applications/{name}/allocations/{namespace}/{alloc}/logs", s.withInspector(s.allocLogs))
	mux.HandleFunc("POST /api/v1/applications/{name}/allocations/{namespace}/{alloc}/exec", s.withInspector(s.execTicket))
}

type inspectHandler func(w http.ResponseWriter, r *http.Request, in Inspector)

func (s *Server) withInspector(h inspectHandler) http.HandlerFunc {
	return s.withCtrl(func(w http.ResponseWriter, r *http.Request, ctrl Controller) {
		in, ok := ctrl.(Inspector)
		if !ok {
			writeError(w, http.StatusNotImplemented, "not_supported", "This agent cannot inspect jobs.")
			return
		}
		h(w, r, in)
	})
}

func (s *Server) inspectFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, reconcile.ErrJobNotFound):
		msg := strings.TrimPrefix(err.Error(), reconcile.ErrJobNotFound.Error()+": ")
		if msg == "" || msg == reconcile.ErrJobNotFound.Error() {
			msg = "Not found."
		} else {
			msg = capitalize(msg) + "."
		}
		writeError(w, http.StatusNotFound, "not_found", msg)
	case errors.Is(err, reconcile.ErrNotFound):
		s.fail(w, err)
	case errors.Is(err, context.Canceled):
	default:
		msg := err.Error()
		if strings.Contains(msg, "403") || strings.Contains(msg, "Permission denied") {
			msg += ". The Nomad token needs the read-logs capability for logs and alloc-exec for the console (see deploy/nomad/caravan.policy.hcl)."
		}
		writeError(w, http.StatusBadGateway, "nomad_error", msg)
	}
}

// --- Job definition ---------------------------------------------------------

// noise are job fields that Nomad sets itself: they differ between Git and
// Nomad without anyone having changed the job.
var noise = []string{"CreateIndex", "ModifyIndex", "JobModifyIndex", "SubmitTime", "Status",
	"StatusDescription", "Stable", "Version", "Dispatched", "ParentID"}

// cleanJob returns the job as a JSON object without the fields Nomad sets.
func cleanJob(j *api.Job) map[string]any {
	if j == nil {
		return nil
	}
	b, err := json.Marshal(j)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	for _, k := range noise {
		delete(m, k)
	}
	return m
}

func (s *Server) jobSpec(w http.ResponseWriter, r *http.Request, in Inspector) {
	sp, err := in.JobSpec(r.PathValue("name"), r.PathValue("namespace"), r.PathValue("job"))
	if err != nil {
		s.inspectFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"namespace": sp.Namespace, "name": sp.Name, "file": sp.File, "source": sp.Source,
		"format": sp.Format, "variables": sp.Variables,
		"desired": cleanJob(sp.Desired), "live": cleanJob(sp.Live),
	})
}

// --- Allocations --------------------------------------------------------------

type allocView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Namespace  string     `json:"namespace"`
	Group      string     `json:"group"`
	Node       string     `json:"node"`
	NodeID     string     `json:"nodeId"`
	Status     string     `json:"status"`
	Desired    string     `json:"desired"`
	Version    uint64     `json:"version"`
	Healthy    *bool      `json:"healthy,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	ModifiedAt time.Time  `json:"modifiedAt"`
	Ports      []portView `json:"ports"`
	Tasks      []taskView `json:"tasks"`
}

type portView struct {
	Label  string `json:"label"`
	Value  int    `json:"value"`
	To     int    `json:"to,omitempty"`
	HostIP string `json:"hostIp"`
}

type taskView struct {
	Name       string      `json:"name"`
	Driver     string      `json:"driver,omitempty"`
	State      string      `json:"state"`
	Failed     bool        `json:"failed"`
	Restarts   uint64      `json:"restarts"`
	StartedAt  *time.Time  `json:"startedAt,omitempty"`
	FinishedAt *time.Time  `json:"finishedAt,omitempty"`
	CPU        int64       `json:"cpu"`    // MHz reserved
	Memory     int64       `json:"memory"` // MB reserved
	Lifecycle  string      `json:"lifecycle,omitempty"`
	Events     []eventView `json:"events"`
}

type eventView struct {
	Time    time.Time `json:"time"`
	Type    string    `json:"type"`
	Message string    `json:"message"`
}

func viewAlloc(a *api.Allocation) allocView {
	v := allocView{
		ID: a.ID, Name: a.Name, Namespace: a.Namespace, Group: a.TaskGroup, Node: a.NodeName, NodeID: a.NodeID,
		Status: a.ClientStatus, Desired: a.DesiredStatus,
		CreatedAt: time.Unix(0, a.CreateTime), ModifiedAt: time.Unix(0, a.ModifyTime),
		Ports: []portView{}, Tasks: []taskView{},
	}
	if a.Job != nil && a.Job.Version != nil {
		v.Version = *a.Job.Version
	}
	if a.DeploymentStatus != nil {
		v.Healthy = a.DeploymentStatus.Healthy
	}
	if ar := a.AllocatedResources; ar != nil {
		for _, p := range ar.Shared.Ports {
			v.Ports = append(v.Ports, portView{Label: p.Label, Value: p.Value, To: p.To, HostIP: p.HostIP})
		}
	}
	tasks := map[string]*api.Task{}
	if a.Job != nil {
		for _, g := range a.Job.TaskGroups {
			if g.Name != nil && *g.Name == a.TaskGroup {
				for _, t := range g.Tasks {
					tasks[t.Name] = t
				}
			}
		}
	}
	names := make([]string, 0, len(tasks))
	for n := range tasks {
		names = append(names, n)
	}
	for n := range a.TaskStates {
		if _, ok := tasks[n]; !ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		tv := taskView{Name: n, Events: []eventView{}}
		if t := tasks[n]; t != nil {
			tv.Driver = t.Driver
			if t.Lifecycle != nil {
				tv.Lifecycle = t.Lifecycle.Hook
			}
		}
		if ar := a.AllocatedResources; ar != nil {
			if tr, ok := ar.Tasks[n]; ok && tr != nil {
				tv.CPU = tr.Cpu.CpuShares
				tv.Memory = tr.Memory.MemoryMB
			}
		}
		if st := a.TaskStates[n]; st != nil {
			tv.State, tv.Failed, tv.Restarts = st.State, st.Failed, st.Restarts
			if !st.StartedAt.IsZero() {
				t := st.StartedAt
				tv.StartedAt = &t
			}
			if !st.FinishedAt.IsZero() {
				t := st.FinishedAt
				tv.FinishedAt = &t
			}
			for _, e := range st.Events {
				msg := e.DisplayMessage
				if msg == "" {
					msg = e.Message
				}
				tv.Events = append(tv.Events, eventView{Time: time.Unix(0, e.Time), Type: e.Type, Message: msg})
			}
		} else {
			tv.State = "pending"
		}
		v.Tasks = append(v.Tasks, tv)
	}
	return v
}

func (s *Server) jobAllocations(w http.ResponseWriter, r *http.Request, in Inspector) {
	allocs, err := in.JobAllocations(r.Context(), r.PathValue("name"), r.PathValue("namespace"), r.PathValue("job"))
	if err != nil {
		s.inspectFail(w, err)
		return
	}
	out := make([]allocView, 0, len(allocs))
	for _, a := range allocs {
		out = append(out, viewAlloc(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"allocations": out})
}

type usageView struct {
	CPUPercent  float64 `json:"cpuPercent"`
	CPUMHz      float64 `json:"cpuMhz"`
	MemoryBytes uint64  `json:"memoryBytes"`
}

func (s *Server) allocStats(w http.ResponseWriter, r *http.Request, in Inspector) {
	st, err := in.Stats(r.Context(), r.PathValue("name"), r.PathValue("namespace"), r.PathValue("alloc"))
	if err != nil {
		s.inspectFail(w, err)
		return
	}
	tasks := map[string]usageView{}
	for name, t := range st.Tasks {
		if t == nil || t.ResourceUsage == nil {
			continue
		}
		u := usageView{}
		if c := t.ResourceUsage.CpuStats; c != nil {
			u.CPUPercent, u.CPUMHz = c.Percent, c.TotalTicks
		}
		if m := t.ResourceUsage.MemoryStats; m != nil {
			u.MemoryBytes = m.RSS
			if u.MemoryBytes == 0 {
				u.MemoryBytes = m.Usage
			}
		}
		tasks[name] = u
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks, "time": time.Unix(0, st.Timestamp)})
}

// --- Logs -----------------------------------------------------------------

// flushWriter flushes each write, so log lines reach the browser at once.
type flushWriter struct {
	w http.ResponseWriter
	f http.Flusher
}

func (f flushWriter) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	if f.f != nil {
		f.f.Flush()
	}
	return n, err
}

func (s *Server) allocLogs(w http.ResponseWriter, r *http.Request, in Inspector) {
	qs := r.URL.Query()
	logType := qs.Get("type")
	if logType == "" {
		logType = "stdout"
	}
	if logType != "stdout" && logType != "stderr" {
		writeError(w, http.StatusBadRequest, "bad_request", "type must be stdout or stderr.")
		return
	}
	task := qs.Get("task")
	if task == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "task is required.")
		return
	}
	tail := int64(64 << 10)
	if v := qs.Get("tail"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 || n > 8<<20 {
			writeError(w, http.StatusBadRequest, "bad_request", "tail must be a number of bytes up to 8 MiB.")
			return
		}
		tail = n
	}
	follow := qs.Get("follow") == "true"
	rc, err := in.Logs(r.Context(), r.PathValue("name"), r.PathValue("namespace"), r.PathValue("alloc"), task, logType, follow, tail)
	if err != nil {
		s.inspectFail(w, err)
		return
	}
	defer rc.Close()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	f, _ := w.(http.Flusher)
	if f != nil {
		f.Flush()
	}
	// The stream ends when the browser goes away (the request context is
	// cancelled) or, without follow, at the end of the log.
	go func() {
		<-r.Context().Done()
		rc.Close()
	}()
	_, _ = io.Copy(flushWriter{w, f}, rc)
}

// --- Console --------------------------------------------------------------

// A console is opened in two steps: an authenticated request checks the
// allocation and returns a ticket, then the WebSocket (where browsers
// cannot send an Authorization header) presents it. Tickets are single use
// and expire after 30 seconds.
type ticket struct {
	app, namespace, alloc, task string
	command                     []string
	expires                     time.Time
}

type tickets struct {
	mu sync.Mutex
	m  map[string]ticket
}

func (t *tickets) issue(tk ticket) string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	id := base64.RawURLEncoding.EncodeToString(b)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]ticket{}
	}
	now := time.Now()
	for k, v := range t.m {
		if now.After(v.expires) {
			delete(t.m, k)
		}
	}
	tk.expires = now.Add(30 * time.Second)
	t.m[id] = tk
	return id
}

func (t *tickets) take(id string) (ticket, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	tk, ok := t.m[id]
	delete(t.m, id)
	if !ok || time.Now().After(tk.expires) {
		return ticket{}, false
	}
	return tk, true
}

func (s *Server) execTicket(w http.ResponseWriter, r *http.Request, in Inspector) {
	if !s.opts.Agent().Console {
		writeError(w, http.StatusForbidden, "console_disabled", "The console is turned off. Turn it on in Settings › Agent & security.")
		return
	}
	var body struct {
		Task    string `json:"task"`
		Command string `json:"command"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Invalid JSON body.")
		return
	}
	cmd := strings.Fields(body.Command)
	if len(cmd) == 0 {
		cmd = []string{"/bin/sh"}
	}
	app, ns, alloc := r.PathValue("name"), r.PathValue("namespace"), r.PathValue("alloc")
	a, err := in.Allocation(r.Context(), app, ns, alloc)
	if err != nil {
		s.inspectFail(w, err)
		return
	}
	if a.ClientStatus != "running" {
		writeError(w, http.StatusConflict, "not_running", "The allocation is not running.")
		return
	}
	id := s.tickets.issue(ticket{app: app, namespace: ns, alloc: a.ID, task: body.Task, command: cmd})
	writeJSON(w, http.StatusOK, map[string]string{"ticket": id})
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	// The default origin check refuses pages from another site.
}

// consoleMessage is what the browser sends: keystrokes or a resize.
type consoleMessage struct {
	Type string `json:"type"` // input or resize
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// wsWriter sends command output as binary WebSocket messages.
type wsWriter struct {
	mu *sync.Mutex
	c  *websocket.Conn
}

func (w wsWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.c.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *Server) console(w http.ResponseWriter, r *http.Request) {
	tk, ok := s.tickets.take(r.URL.Query().Get("ticket"))
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "The console ticket is missing or expired. Open the console again.")
		return
	}
	ctrl := s.opts.Controller()
	in, isIn := ctrl.(Inspector)
	if ctrl == nil || !isIn || !s.opts.Agent().Console {
		writeError(w, http.StatusServiceUnavailable, "not_available", "The console is not available.")
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // the upgrader answered
	}
	defer conn.Close()

	var mu sync.Mutex
	send := func(v any) {
		mu.Lock()
		defer mu.Unlock()
		_ = conn.WriteJSON(v)
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stdinR, stdinW := io.Pipe()
	size := make(chan api.TerminalSize, 4)
	go func() {
		defer cancel()
		defer stdinW.Close()
		conn.SetReadLimit(1 << 20)
		for {
			var m consoleMessage
			if err := conn.ReadJSON(&m); err != nil {
				return
			}
			switch m.Type {
			case "input":
				if _, err := stdinW.Write([]byte(m.Data)); err != nil {
					return
				}
			case "resize":
				if m.Cols > 0 && m.Rows > 0 && m.Cols < 1000 && m.Rows < 1000 {
					select {
					case size <- api.TerminalSize{Width: m.Cols, Height: m.Rows}:
					default:
					}
				}
			}
		}
	}()
	out := wsWriter{&mu, conn}
	code, err := in.Exec(ctx, tk.app, tk.namespace, tk.alloc, tk.task, tk.command, stdinR, out, out, size)
	if err != nil && !errors.Is(err, context.Canceled) {
		msg := err.Error()
		if strings.Contains(msg, "403") || strings.Contains(msg, "Permission denied") {
			msg = "Nomad refused: the token needs the alloc-exec capability (see deploy/nomad/caravan.policy.hcl)."
		}
		send(map[string]any{"type": "error", "message": msg})
	} else {
		send(map[string]any{"type": "exit", "code": code})
	}
	mu.Lock()
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	mu.Unlock()
}
