package engine

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"refill/internal/world"
)

func TestTheInterviewRoom(t *testing.T) {
	s := newDesk(t)
	s.e.Base = "http://127.0.0.1:8790"
	for _, x := range []string{"One sales person left, need someone Monday, same as last time", "yes"} {
		s.ok(s.e.Hear(context.Background(), x, 0))
	}
	s.run()
	s.e.db.Exec(`UPDATE candidates SET lang='en'`)
	if _, err := s.e.Room(1, ""); !errors.Is(err, ErrRoom) {
		t.Fatalf("a room before there is an interview: %v", err)
	}
	link := func(conv int) string {
		var text string
		s.e.db.QueryRow(`SELECT text FROM messages WHERE conv=? AND kind IN ('confirm','info') ORDER BY id DESC LIMIT 1`, conv).Scan(&text)
		m := regexp.MustCompile(`http://127\.0\.0\.1:8790/room\?k=(\w{20,})`).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("no link in %q", text)
		}
		return m[1]
	}
	s.says(1, "yes", "held", "video call")
	first := link(1)

	boss, err := s.e.Room(1, "")
	s.ok(err)
	var cv world.Resume
	s.ok(json.Unmarshal(boss["resume"].(json.RawMessage), &cv))
	if cv.Headline == "" || cv.School == "" || len(cv.Skills) == 0 || boss["undecided"] != true || !strings.HasSuffix(boss["link"].(string), first) {
		t.Fatalf("the manager's side: %v %+v", boss, cv)
	}
	them, err := s.e.Room(0, first)
	s.ok(err)
	for _, private := range []string{"resume", "last_pay", "link", "km", "undecided"} {
		if _, there := them[private]; there {
			t.Errorf("the candidate can see %s", private)
		}
	}
	if them["interview"] == "" || them["name"] != boss["name"] {
		t.Errorf("the candidate's side: %v", them)
	}

	// They lose the link, and get the same one again.
	s.says(1, "Please send the video link again", "held", first)

	// They cancel: their link stops working, and the next person has their own.
	s.says(2, "yes", "backup", "")
	s.says(1, "Sorry, I can't come", "cancelled", "")
	if _, err := s.e.Room(0, first); !errors.Is(err, ErrRoom) {
		t.Fatalf("the old link still works: %v", err)
	}
	s.says(2, "yes", "held", "")
	if link(2) == first {
		t.Fatal("two people share a link")
	}
	// Someone who comes back doesn't get the old link's room.
	s.ok(s.e.Decide(2, false))
	s.run()
	s.says(1, "Actually yes, I am interested", "held", "")
	if link(1) == first {
		t.Fatal("the old link works again")
	}
	s.ok(s.e.Decide(1, true))
	s.run()
	r, err := s.e.Room(1, "")
	s.ok(err)
	if r["undecided"] != false || r["state"] != "hired" {
		t.Errorf("after hiring: %v", r)
	}
}

func TestInterviewsBookedBeforeRoomsExistedGetOne(t *testing.T) {
	s := newStage(t)
	s.says(1, "yes", "held", "")
	s.e.db.Exec(`DELETE FROM rooms`)
	s.e.db.Exec(`DELETE FROM resumes`)
	s.ok(s.e.tx("open", func(t *tx) error { s.e.resumes(t, s.clock); return nil }))
	if _, err := s.e.Room(1, ""); err != nil {
		t.Fatal(err)
	}
}
