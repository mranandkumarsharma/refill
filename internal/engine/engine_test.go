package engine

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"refill/internal/lang"
	"refill/internal/world"
)

// stuck is a model that never answers.
type stuck struct{ asked chan struct{} }

func (s stuck) Name() string { return "stuck" }
func (s stuck) Act(ctx context.Context, _ lang.Turn) (lang.Reply, error) {
	select {
	case s.asked <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return lang.Reply{}, ctx.Err()
}
func (s stuck) Group(ctx context.Context, _ lang.GroupTurn) (lang.GroupReply, error) {
	<-ctx.Done()
	return lang.GroupReply{}, ctx.Err()
}
func (s stuck) Manage(context.Context, lang.Desk) (lang.Command, error) {
	return lang.Command{}, errors.New("not now")
}

func TestASlowModelDoesNotHoldUpDecisions(t *testing.T) {
	dir, clock := t.TempDir(), time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)
	w, err := world.Open(filepath.Join(dir, "world.db"), 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	m := stuck{make(chan struct{}, 1)}
	e, err := Open(filepath.Join(dir, "refill.db"), w, m, 1, func() time.Time { return clock })
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	work := func() {
		t.Helper()
		for {
			if did, err := e.Work(); err != nil {
				t.Fatal(err)
			} else if !did {
				return
			}
		}
	}
	for _, s := range []string{"Two sales staff left, need them Monday, same as last time", "yes"} {
		if err := e.Hear(ctx, s, 0); err != nil {
			t.Fatal(err)
		}
	}
	work()
	clock = clock.Add(5 * time.Hour) // replies are in, and reminders are due
	done := make(chan error, 1)
	go func() { _, err := e.Listen(ctx); done <- err }()
	select {
	case <-m.asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the model was never asked")
	}
	work()
	var reminders int
	e.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE kind='nudge'`).Scan(&reminders)
	unread, _ := w.Unread(clock.UnixMilli())
	for conv := range unread {
		var n int
		if e.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE conv=? AND kind='nudge'`, conv).Scan(&n); n > 0 {
			t.Fatal("reminded someone whose reply was waiting to be read")
		}
	}
	if len(unread) == 0 || reminders == 0 {
		t.Fatalf("the test needs both unread replies (%d) and reminders (%d)", len(unread), reminders)
	}
	if err := e.Stop(); err != nil {
		t.Fatal(err)
	}
	work()
	v, err := e.View()
	if err != nil {
		t.Fatal(err)
	}
	if s := v["refill"].([]Row)[0]["status"]; s != "stopped" {
		t.Fatalf("status %v while the model was busy", s)
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("a reply that was never read must stay in the inbox")
	}
}
