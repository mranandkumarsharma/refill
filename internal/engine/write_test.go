package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"refill/internal/lang"
	"refill/internal/world"
)

type stage struct {
	*testing.T
	e     *Engine
	w     *world.World
	clock time.Time
}

// newDesk is a store with nothing going on. newStage starts a request there and
// sends the first messages; no simulated reply has arrived yet.
func newDesk(t *testing.T) *stage {
	s := &stage{T: t, clock: time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	var err error
	if s.w, err = world.Open(filepath.Join(dir, "world.db"), 1, 1); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.w.Close() })
	if s.e, err = Open(filepath.Join(dir, "refill.db"), s.w, nil, 1, func() time.Time { return s.clock }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.e.Close() })
	return s
}

func newStage(t *testing.T) *stage {
	s := newDesk(t)
	for _, x := range []string{"One sales person left, need someone Monday, same as last time", "yes"} {
		s.ok(s.e.Hear(context.Background(), x, 0))
	}
	s.run()
	return s
}

func (s *stage) ok(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

func (s *stage) run() {
	s.Helper()
	for {
		did, err := s.e.Step(context.Background())
		s.ok(err)
		if !did {
			s.ok(s.e.Check())
			return
		}
	}
}

// says plays the candidate, then checks the state and Arya's last words.
func (s *stage) says(conv int, text, state, words string) {
	s.Helper()
	s.ok(s.e.WriteAsThem(conv, text))
	s.run()
	s.is(conv, text, state, words)
}

func (s *stage) is(conv int, after, state, words string) {
	s.Helper()
	var got, last string
	s.e.db.QueryRow(`SELECT state FROM convs WHERE id=?`, conv).Scan(&got)
	s.e.db.QueryRow(`SELECT text FROM messages WHERE conv=? AND dir='out' ORDER BY id DESC LIMIT 1`, conv).Scan(&last)
	if got != state || !strings.Contains(last, words) {
		s.Fatalf("after %q: state %s, want %s; last words %q, want %q in them", after, got, state, last, words)
	}
}

func TestPlayingACandidate(t *testing.T) {
	t.Run("asks for more, then takes the usual pay", func(t *testing.T) {
		s := newStage(t)
		s.e.db.Exec(`UPDATE candidates SET lang='en'`)
		s.says(1, "Where is the store?", "asked", "Whitefield")
		s.says(1, "I want 24000", "approval", "isn't agreed yet")
		s.says(1, "What is the pay?", "approval", "₹22,000")
		s.says(1, "ok 22000 is fine, yes", "held", "₹22,000 a month")
		var pending int
		s.e.db.QueryRow(`SELECT COUNT(*) FROM approvals WHERE status='pending'`).Scan(&pending)
		if pending != 0 {
			t.Fatal("the manager is still being asked about the old figure")
		}
		var told int
		s.e.db.QueryRow(`SELECT COUNT(*) FROM manager WHERE text LIKE '%after all%'`).Scan(&told)
		if told != 1 {
			t.Fatal("the manager wasn't told that the pay question is over")
		}
		s.says(1, "actually I want 25000", "held", "₹22,000")
		s.says(2, "yes", "backup", "waiting list")
		s.says(1, "Sorry, I can't come", "cancelled", "No problem")
		s.is(2, "the place opened", "offered", "place has opened")
		s.says(2, "yes", "held", "a place is held")
	})
	t.Run("no, then yes", func(t *testing.T) {
		s := newStage(t)
		s.e.db.Exec(`UPDATE candidates SET lang='en'`)
		s.says(3, "No, thanks", "no", "No problem")
		s.says(3, "Actually yes, I am interested", "held", "a place is held")
		s.says(3, "Shift timing kya hai?", "held", "Shift 10 am to 7 pm hai") // their language, not ours
	})
	t.Run("the simulated person keeps quiet", func(t *testing.T) {
		s := newStage(t)
		s.says(1, "yes", "held", "")
		s.clock = s.clock.Add(48 * time.Hour)
		s.run()
		var n int
		s.e.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE conv=1 AND dir='in'`).Scan(&n)
		if n != 1 {
			t.Fatalf("%d replies from someone who wrote once", n)
		}
	})
	t.Run("two quick messages are read in order", func(t *testing.T) {
		s := newStage(t)
		s.ok(s.e.WriteAsThem(1, "yes"))
		s.ok(s.e.WriteAsThem(1, "Sorry, I can't come"))
		s.run()
		s.is(1, "both", "cancelled", "")
	})
}

func TestTheManagerStepsIn(t *testing.T) {
	s := newStage(t)
	s.e.db.Exec(`UPDATE candidates SET lang='en'`)
	s.says(1, "blah blah", "asked", "yes or no")
	s.says(1, "blah blah", "for_you", "store's team")
	s.says(1, "yes", "for_you", "store's team") // it is the manager's chat now
	if err := s.e.WriteAsManager(1, "Come for 26,000"); !errors.Is(err, ErrPay) {
		t.Fatalf("another pay figure went out: %v", err)
	}
	s.ok(s.e.WriteAsManager(1, "Hello, this is the manager. Would you like the job?"))
	s.run()
	s.is(1, "the manager wrote", "asked", "this is the manager")
	s.says(1, "yes", "held", "a place is held")
	s.ok(s.e.Decide(1, true))
	s.run()
	if err := s.e.WriteAsThem(2, "yes"); !errors.Is(err, ErrOver) {
		t.Fatalf("wrote into a finished request: %v", err)
	}
	s.says(1, "What are the shift timings?", "hired", "10 am to 7 pm")
}

// boss is a model that wants to do one thing, whatever the manager says.
type boss struct {
	stuck
	c lang.Command
}

func (b *boss) Manage(context.Context, lang.Desk) (lang.Command, error) { return b.c, nil }

func TestWhatTheManagerSaysIsChecked(t *testing.T) {
	s := newStage(t)
	s.says(1, "yes", "held", "")
	var name string
	s.e.db.QueryRow(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.id=1`).Scan(&name)
	first, _, _ := strings.Cut(name, " ")
	b := &boss{}
	s.e.model = b
	last := func() (m string) {
		s.e.db.QueryRow(`SELECT text FROM manager ORDER BY id DESC LIMIT 1`).Scan(&m)
		return
	}
	for _, c := range []struct {
		say   string
		model lang.Command
		want  string // in Arya's answer
	}{
		{"what's going on", lang.Command{Do: "reply", Message: "One place is held."}, "One place is held."},
		{"what's going on", lang.Command{Do: "reply", Message: "There are 77 people waiting."}, "So far"},      // invented figure: the plain status instead
		{"stop it", lang.Command{Do: "reply", Message: "I've stopped the request."}, "stop the whole request"}, // claims what a reply can't do
		{"who should I take?", lang.Command{Do: "hire", Names: []string{name}}, "please press Hire"},
		{"don't hire " + first, lang.Command{Do: "hire", Names: []string{name}}, "please press Hire"},
		{"ok", lang.Command{Do: "agree"}, "So far"},
		{"too much, stick to 22", lang.Command{Do: "agree"}, "So far"},
		{"3 more for sales", lang.Command{Do: "request"}, "still filling"},
	} {
		b.c = c.model
		s.ok(s.e.Hear(context.Background(), c.say, 0))
		if !strings.Contains(last(), c.want) {
			t.Errorf("%q: Arya said %q, want %q in it", c.say, last(), c.want)
		}
		s.is(1, c.say, "held", "")
	}
	b.c = lang.Command{Do: "hire"}
	s.ok(s.e.Hear(context.Background(), "take "+first+", great person", 0))
	s.is(1, "take them", "hired", "")
	if !strings.Contains(last(), name) {
		t.Errorf("Arya said %q", last())
	}
}

// The model reads "yes" rightly but copies terms off the screen, or adds its
// own. A yes is to what the manager saw.
func TestAYesCannotChangeTheTerms(t *testing.T) {
	for _, c := range []struct {
		say, status string
		count       int
		day         string
	}{
		{"yes", "running", 1, "Monday"},
		{"yes, but make it 3 people", "asking", 3, "Monday"},
		{"yes but from Tuesday", "asking", 1, "Tuesday"},
	} {
		s := newDesk(t)
		s.ok(s.e.Hear(context.Background(), "One sales person left, need someone Monday, same as last time", 0))
		b := &boss{c: lang.Command{Do: "start", Note: lang.Note{Role: "Warehouse Associate", Count: 9, Day: "Mon 28 Dec", Pay: 90000}}}
		s.e.model = b
		s.ok(s.e.Hear(context.Background(), c.say, 0))
		var status, role, day string
		var count, pay int
		s.ok(s.e.db.QueryRow(`SELECT status,role,openings,day,pay FROM refills`).Scan(&status, &role, &count, &day, &pay))
		if status != c.status || role != "Sales Associate" || count != c.count || day != c.day || pay != 22000 {
			t.Errorf("%q: %s, %d × %s, %s, %d", c.say, status, count, role, day, pay)
		}
	}
}
