package engine

import (
	"context"
	"strings"
	"testing"

	"refill/internal/lang"
)

// The words are from a real chat. The model refused, though nobody had been messaged.
func TestThePayCanChangeBeforeYes(t *testing.T) {
	s := newDesk(t)
	hear := func(text, want string) {
		t.Helper()
		s.ok(s.e.Hear(context.Background(), text, 0))
		var said string
		s.e.db.QueryRow(`SELECT text FROM manager ORDER BY id DESC LIMIT 1`).Scan(&said)
		if !strings.Contains(said, want) {
			t.Errorf("%q: she said %q, want %q in it", text, said, want)
		}
	}
	hear("I need 1 Delivery Executive by Monday, same as last time", "₹21,000")
	s.e.model = &boss{c: lang.Command{Do: "reply", Message: "I cannot change the pay or terms of a request that is running."}}
	hear("no I want the salary to be 20000", "Changed. It's now 1 × Delivery Executive in Whitefield, 9 am to 6 pm, ₹20,000 a month")
	hear("make it 2000", "full pay for a month")
	hear("make the shift 8 to 5", "8 am to 5 pm")
	hear("shift 9 to 6", "9 am to 6 pm")
	hear("make the pay 22000", "₹22,000 a month")
	hear("20 thousand", "now 1 × Delivery Executive in Whitefield, 9 am to 6 pm, ₹20,000")
	s.e.model = &boss{c: lang.Command{Do: "request"}}
	hear("hmm change it", "didn't catch")
	hear("increase it by 5000", "didn't catch")
	s.e.model = nil
	hear("yes", "On it")
	s.run()
	hear("make the salary 25000", "already been offered ₹20,000")
	if n := s.count(`SELECT COUNT(*) FROM messages WHERE dir='out' AND text LIKE '%20,000%' AND text NOT LIKE '%21,000%'`); n == 0 {
		t.Error("people weren't offered the new pay")
	}
	if n := s.count(`SELECT COUNT(*) FROM messages WHERE text LIKE '%21,000%' OR text LIKE '%22,000%'`); n != 0 {
		t.Errorf("%d messages have an old pay", n)
	}
}
