package engine

import (
	"errors"
	"fmt"
	"strings"

	"refill/internal/lang"
)

// Extra interviews let the manager see more people than there are places. They
// never promise a place, so nobody can be promised one twice.

var ErrFull = errors.New("every place is taken. Turn one of the others down first, and then hire this person")

const mostExtra = 10

// and joins names: "A", "A and B", "A, B and C".
func and(names []string) string {
	if n := len(names); n > 1 {
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	return strings.Join(names, "")
}

// called finds someone in this request by name.
func (t *tx) called(r refill, name, states string) (conv, bool) {
	var id int
	if !t.get(&id, `SELECT v.id FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=? AND c.name=? AND v.state IN (`+states+`)`, r.id, name) {
		return conv{}, false
	}
	return t.conv(id)
}

func (t *tx) extras(r refill) (n int) {
	t.get(&n, `SELECT COUNT(*) FROM extras WHERE refill=?`, r.id)
	return
}

// addExtra books an extra interview, with a room, for someone who is waiting.
func (e *Engine) addExtra(t *tx, r refill, c conv) string {
	slot := e.slot(t, r)
	t.do(`INSERT INTO extras(conv,refill,interview) VALUES(?,?,?)`, c.id, r.id, slot)
	t.newRoom(c.id)
	e.set(t, c, "extra", "extra interview "+slot, 0)
	t.say(r, c, "extra")
	t.event("Extra interview for %s, %s.", c.name, slot)
	return slot
}

// planExtra books what the manager asked for as people become free for it. It
// messages more of the bench if nobody is left who could still say yes.
func (e *Engine) planExtra(t *tx, r refill) bool {
	if t.extras(r) >= r.extra {
		return false
	}
	var id, live int
	if t.get(&id, `SELECT id FROM convs WHERE refill=? AND state='backup' ORDER BY since,id LIMIT 1`, r.id) {
		c, _ := t.conv(id)
		slot := e.addExtra(t, r, c)
		t.tell("I've booked the extra interview: %s, %s. It has a video room, with their resume.", c.name, slot)
		return true
	}
	t.get(&live, `SELECT COUNT(*) FROM convs WHERE refill=? AND state IN ('asked','offered','approval','wants_more')`, r.id)
	return live == 0 && e.wave(t, r) > 0
}

// more books extra interviews now, from the waiting list, and messages more
// people if there aren't enough.
func (e *Engine) more(t *tx, r refill, c lang.Command) {
	n := max(c.Count, len(c.Names), 1)
	if n += r.extra; n > mostExtra {
		t.tell("That would be more than %d extra interviews. Turn someone down first.", mostExtra)
		return
	}
	n -= r.extra
	t.do(`UPDATE refills SET extra=extra+? WHERE id=?`, n, r.id)
	var booked []string
	book := func(p conv) {
		booked = append(booked, p.name+", "+e.addExtra(t, r, p))
	}
	for _, name := range c.Names { // the manager may pick from the waiting list
		if p, ok := t.called(r, name, "'backup'"); ok {
			book(p)
		}
	}
	for len(booked) < n {
		var id int
		if !t.get(&id, `SELECT id FROM convs WHERE refill=? AND state='backup' ORDER BY since,id LIMIT 1`, r.id) {
			break
		}
		p, _ := t.conv(id)
		book(p)
	}
	msg := ""
	if len(booked) > 0 {
		msg = "Done. Extra interview" + map[bool]string{true: "", false: "s"}[len(booked) == 1] + " booked: " + strings.Join(booked, "; ") + ". Each has a video room, with their resume. No place is promised to them yet."
	}
	if left := n - len(booked); left > 0 {
		who := map[bool]string{true: "next person", false: fmt.Sprintf("next %d people", left)}[left == 1]
		says := map[bool]string{true: "says", false: "say"}[left == 1]
		if sent := e.wave(t, r); sent > 0 {
			msg += fmt.Sprintf(" Nobody else is on the waiting list, so I've messaged %d more people from the bench. The %s to say yes will get an interview.", sent, who)
		} else {
			msg += fmt.Sprintf(" Nobody else is on the waiting list, and I've already messaged everyone on the bench who fits. If the %s who can still answer %s yes, I'll book it.", who, says)
		}
	}
	t.tell("%s", strings.TrimSpace(msg))
}
