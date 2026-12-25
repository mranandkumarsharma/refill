package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func (s *stage) count(q string, a ...any) (n int) {
	s.Helper()
	s.ok(s.e.db.QueryRow(q, a...).Scan(&n))
	return
}

// lastPost is what Arya last said in the group.
func (s *stage) lastPost() (kind, text string) {
	s.e.db.QueryRow(`SELECT kind,text FROM posts WHERE who='arya' ORDER BY id DESC LIMIT 1`).Scan(&kind, &text)
	return
}

func TestTheGroup(t *testing.T) {
	s := newStage(t)
	s.e.db.Exec(`UPDATE candidates SET lang='en'`)
	if k, text := s.lastPost(); k != "open" || !strings.Contains(text, "private") {
		t.Fatalf("no welcome: %s %q", k, text)
	}
	say := func(conv int, text, kind, words string) {
		t.Helper()
		before := s.count(`SELECT COUNT(*) FROM posts WHERE who='arya'`)
		s.ok(s.e.WriteInGroup(conv, text))
		s.run()
		if kind == "" {
			if s.count(`SELECT COUNT(*) FROM posts WHERE who='arya'`) != before {
				t.Fatalf("%q: Arya spoke when she had no need to", text)
			}
			return
		}
		if k, got := s.lastPost(); k != kind || !strings.Contains(got, words) {
			t.Fatalf("%q: %s %q, want %s %q", text, k, got, kind, words)
		}
	}
	say(1, "What are the shift timings?", "answer", "10 am to 7 pm")
	say(2, "Is there parking?", "unknown", "The manager can answer")
	say(3, "Good morning everyone", "", "")

	// Nothing said in front of others changes a place or a pay.
	say(1, "yes", "private", "your own chat")
	s.is(1, "yes, in the group", "asked", "I saw your message in the group")
	say(1, "I want 24000", "private", "your own chat")
	s.is(1, "pay, in the group", "asked", "")
	if n := s.count(`SELECT COUNT(*) FROM messages WHERE conv=1 AND kind='from_group'`); n != 1 {
		t.Errorf("asked the same thing in private %d times", n)
	}
	if n := s.count(`SELECT COUNT(*) FROM approvals`) + s.count(`SELECT COUNT(*) FROM seats WHERE status<>'open'`); n != 0 {
		t.Error("the group changed a pay or a place")
	}
	s.says(1, "yes", "held", "a place is held") // in private, it counts
	say(1, "Sorry, I can't come", "private", "")
	s.is(1, "a cancellation in the group", "held", "")
	if n := s.count(`SELECT COUNT(*) FROM posts WHERE who='arya' AND (text LIKE '%held%' OR text LIKE '%interview is%' OR text LIKE '%/room%')`); n != 0 {
		t.Error("something private was said in the group")
	}

	if err := s.e.WriteInGroup(0, "I can pay 26,000"); !errors.Is(err, ErrPay) {
		t.Errorf("another pay went out to everyone: %v", err)
	}
	s.ok(s.e.WriteInGroup(0, "Interviews are tomorrow. Any questions?"))
	s.run()
	if n := s.count(`SELECT COUNT(*) FROM posts WHERE who='manager' AND sent=1`); n != 1 {
		t.Error("the manager's words didn't go out")
	}
	s.clock = s.clock.Add(time.Hour)
	s.run()
	if n := s.count(`SELECT COUNT(*) FROM posts WHERE key LIKE 'g1-%-by-%'`); n < 4 {
		t.Errorf("only %d people wrote back", n)
	}

	s.says(4, "No, thanks", "no", "")
	if err := s.e.WriteInGroup(4, "hello"); !errors.Is(err, ErrLeft) {
		t.Errorf("someone who left can still write: %v", err)
	}
	s.ok(s.e.Decide(1, true))
	s.run()
	if k, _ := s.lastPost(); k != "close" {
		t.Error("the group didn't close")
	}
	if err := s.e.WriteInGroup(0, "hello"); !errors.Is(err, ErrOver) {
		t.Errorf("wrote in a closed group: %v", err)
	}
}

func TestTheManagersOrders(t *testing.T) {
	s := newStage(t)
	s.e.db.Exec(`UPDATE candidates SET lang='en'`)
	name := func(conv int) (n string) {
		s.e.db.QueryRow(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.id=?`, conv).Scan(&n)
		return
	}
	first := func(conv int) string { f, _, _ := strings.Cut(name(conv), " "); return f }
	tell := func(text, want string) {
		t.Helper()
		s.ok(s.e.Hear(context.Background(), text, 0))
		var got string
		s.e.db.QueryRow(`SELECT text FROM manager ORDER BY id DESC LIMIT 1`).Scan(&got)
		if !strings.Contains(got, want) {
			t.Fatalf("%q: Arya said %q, want %q in it", text, got, want)
		}
		s.run()
	}
	s.says(1, "yes", "held", "a place is held")
	s.says(2, "yes", "backup", "waiting list")

	// One more person: from the waiting list, with a time and a room, and no promise.
	tell("I need one more person for the interview tho", name(2))
	s.is(2, "an extra interview", "extra", "a place isn't promised")
	if _, err := s.e.Room(2, ""); err != nil {
		t.Fatalf("no room: %v", err)
	}
	if s.count(`SELECT COUNT(DISTINCT i) FROM (SELECT interview i FROM seats UNION ALL SELECT interview FROM extras)`) != 2 {
		t.Fatal("two interviews at the same time")
	}
	tell("hire "+name(2), "Turn someone down first") // the only place is taken
	s.is(2, "hired without a place", "extra", "")
	if err := s.e.Decide(2, true); !errors.Is(err, ErrFull) {
		t.Fatalf("hired from the card without a place: %v", err)
	}

	// Not an order: a question, a doubt, a "don't", or no name.
	for _, x := range []string{"should I cancel " + first(1) + "?", "don't cancel " + first(1), "if I cancel " + first(1), "cancel"} {
		s.ok(s.e.Hear(context.Background(), x, 0))
		s.run()
		s.is(1, x, "held", "")
	}

	// Turned down by name: the extra interview gets the place, and keeps its time.
	var slot string
	s.e.db.QueryRow(`SELECT interview FROM extras`).Scan(&slot)
	tell("cancel "+name(1), "I've told "+name(1))
	s.is(1, "cancel", "released", "won't be going ahead")
	s.is(2, "the place opened", "held", slot)

	// Nobody is waiting: more of the bench is messaged, and the next yes is booked.
	asked := s.count(`SELECT COUNT(*) FROM convs`)
	tell("find me another candidate", "messaged")
	if s.count(`SELECT COUNT(*) FROM convs`) <= asked {
		t.Fatal("she said she messaged more people, and didn't")
	}
	s.says(5, "yes", "extra", "a place isn't promised")
	s.says(5, "Sorry, I can't come", "cancelled", "")
	s.says(6, "yes", "extra", "") // so the next one gets it

	tell("stop the request", "Stopped")
	for _, conv := range []int{2, 6} {
		s.is(conv, "stop", "closed", "")
	}
	if s.count(`SELECT COUNT(*) FROM rooms`)+s.count(`SELECT COUNT(*) FROM extras`) != 0 {
		t.Error("rooms left open")
	}
}
