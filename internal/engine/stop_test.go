package engine

import (
	"context"
	"strings"
	"testing"

	"refill/internal/lang"
)

func TestStoppingInEveryPhase(t *testing.T) {
	s := newDesk(t)
	b := &boss{c: lang.Command{Do: "stop"}}
	hear := func(text, want, status string) {
		t.Helper()
		s.ok(s.e.Hear(context.Background(), text, 0))
		var said, now string
		s.e.db.QueryRow(`SELECT text FROM manager ORDER BY id DESC LIMIT 1`).Scan(&said)
		s.e.db.QueryRow(`SELECT status FROM refills ORDER BY id DESC LIMIT 1`).Scan(&now)
		if !strings.Contains(said, want) || now != status {
			t.Errorf("%q: she said %q (want %q), and the request is %q (want %q)", text, said, want, now, status)
		}
	}
	const need = "One sales person left, need someone Monday, same as last time"
	s.e.model = b
	hear("close this", "nothing to stop", "")
	s.e.model = nil
	hear(need, "Shall I message", "asking")
	s.e.model = b
	hear("cancel it", "Nobody was messaged", "stopped")
	hear("stop the request", "nothing to stop", "stopped")
	s.e.model = nil
	hear(need, "Shall I message", "asking")
	hear("yes", "On it", "running")
	s.run()
	s.e.model = b
	hear("close this", "say \"stop the request\"", "running")
	s.e.model = nil // the candidate's reply isn't for the pretend model
	s.says(1, "yes", "held", "")
	s.ok(s.e.Decide(1, true))
	s.run()
	s.e.model = b
	hear("close this", "already finished", "filled")
	hear("close this out", "already finished", "filled")
	hear("stop the request", "already finished", "filled")
	s.e.model = nil // the plain rules must not take it for a new request
	hear("stop the request", "already finished", "filled")
	hear("close this", "already finished", "filled")
	hear(need, "Shall I message", "asking") // terms that are dropped don't hide the last hire
	hear("cancel the request", "Nobody was messaged", "stopped")
	s.e.model = &boss{c: lang.Command{Do: "reply", Message: "I hired 77 people."}}
	hear("ok who did you hire?", "Last time you hired ", "stopped")
	if n := s.count(`SELECT COUNT(*) FROM convs WHERE state='hired'`); n != 1 {
		t.Errorf("%d hired after all that", n)
	}
}
