package server

import (
	"testing"
	"time"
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
