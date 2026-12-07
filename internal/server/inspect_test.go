package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CaravanOss/caravan/internal/reconcile"
)

func TestConsoleTickets(t *testing.T) {
	var ts tickets
	id := ts.issue(ticket{app: "web", alloc: "a1", task: "main"})
	if len(id) < 30 {
		t.Fatalf("ticket %q is too short to be unguessable", id)
	}
	tk, ok := ts.take(id)
	if !ok || tk.app != "web" || tk.task != "main" {
		t.Fatalf("take = %+v, %v", tk, ok)
	}
	if _, ok := ts.take(id); ok {
		t.Fatal("a ticket was used twice")
	}

	id = ts.issue(ticket{app: "web"})
	ts.mu.Lock()
	e := ts.m[id]
	e.expires = time.Now().Add(-time.Second)
	ts.m[id] = e
	ts.mu.Unlock()
	if _, ok := ts.take(id); ok {
		t.Fatal("an expired ticket was accepted")
	}
	if _, ok := ts.take("bogus"); ok {
		t.Fatal("an unknown ticket was accepted")
	}
}

func TestInspectFailEmptyMessage(t *testing.T) {
	s := &Server{}
	for _, err := range []error{
		reconcile.ErrJobNotFound,
		fmt.Errorf("%w: ", reconcile.ErrJobNotFound),
		fmt.Errorf("%w: missing job", reconcile.ErrJobNotFound),
	} {
		rec := httptest.NewRecorder()
		s.inspectFail(rec, err)
		if rec.Code != http.StatusNotFound {
			t.Errorf("err=%v status=%d, want 404", err, rec.Code)
		}
	}
}
