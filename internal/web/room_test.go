package web

import (
	"testing"
	"time"
)

func TestTheTwoSidesMeet(t *testing.T) {
	var c calls
	now := time.Now()
	const boss, them = 0, 1
	if c.meet(1, boss, side{Me: "a"}, now) != nil {
		t.Fatal("someone is there already")
	}
	if o := c.meet(1, them, side{}, now); o == nil || o.Me != "a" {
		t.Fatal("a page that is only looking should see who is there")
	}
	if c.meet(1, boss, side{Me: "a"}, now) != nil {
		t.Fatal("a page that is only looking counts as there")
	}
	c.meet(1, them, side{Me: "b"}, now)
	if c.meet(2, boss, side{Me: "x"}, now) != nil {
		t.Fatal("two rooms are mixed up")
	}
	c.meet(1, boss, side{}, now) // the manager opens the room in a second tab
	if o := c.meet(1, them, side{Me: "b"}, now); o == nil || o.Me != "a" {
		t.Fatal("the second tab pushed out the first")
	}
	c.meet(1, them, side{Me: "old", Left: true}, now) // a late goodbye from an earlier page
	if c.meet(1, boss, side{Me: "a"}, now) == nil {
		t.Fatal("an old page's goodbye ended the new one")
	}
	c.meet(1, them, side{Me: "b", Left: true}, now)
	if c.meet(1, boss, side{Me: "a"}, now) != nil {
		t.Fatal("still there after leaving")
	}
	if c.meet(1, them, side{Me: "c"}, now.Add(6*time.Second)) != nil {
		t.Fatal("still there after going quiet")
	}
}
