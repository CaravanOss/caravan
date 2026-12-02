package reconcile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// historyLimit is the number of operations kept per application.
const historyLimit = 50

// HistoryStore keeps the recent operations of each application in JSON files
// so they survive restarts.
type HistoryStore struct {
	dir string
	mu  sync.Mutex
	ops map[string][]Operation
}

// NewHistoryStore returns a store writing to dir. An empty dir keeps the
// history in memory only.
func NewHistoryStore(dir string) (*HistoryStore, error) {
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	return &HistoryStore{dir: dir, ops: map[string][]Operation{}}, nil
}

func (h *HistoryStore) file(app string) string {
	return filepath.Join(h.dir, app+".json")
}

func (h *HistoryStore) load(app string) []Operation {
	if ops, ok := h.ops[app]; ok {
		return ops
	}
	var ops []Operation
	if h.dir != "" {
		if raw, err := os.ReadFile(h.file(app)); err == nil {
			_ = json.Unmarshal(raw, &ops)
		}
	}
	h.ops[app] = ops
	return ops
}

// List returns the operations of an application, newest first.
func (h *HistoryStore) List(app string) []Operation {
	h.mu.Lock()
	defer h.mu.Unlock()
	ops := h.load(app)
	out := make([]Operation, len(ops))
	copy(out, ops)
	return out
}

// Last returns the most recent operation, if any.
func (h *HistoryStore) Last(app string) *Operation {
	h.mu.Lock()
	defer h.mu.Unlock()
	ops := h.load(app)
	if len(ops) == 0 {
		return nil
	}
	op := ops[0]
	return &op
}

// Add records a finished operation.
func (h *HistoryStore) Add(app string, op Operation) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	ops := append([]Operation{op}, h.load(app)...)
	if len(ops) > historyLimit {
		ops = ops[:historyLimit]
	}
	h.ops[app] = ops
	if h.dir == "" {
		return nil
	}
	raw, err := json.MarshalIndent(ops, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.file(app) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, h.file(app))
}
