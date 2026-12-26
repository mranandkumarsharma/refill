package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"refill/internal/lang"
	"refill/internal/world"
)

// The group is one open chat for each request: the manager, Arya and everyone
// she has messaged. It is for talk. Nothing said in it changes a pay, a place
// or an interview; Arya takes those to the person's own chat.

// left are the states of people who are out of a request, and so of its group.
const left = `('no','cancelled','released','closed')`

// post puts something in the group, to be sent like any other message.
func (t *tx) post(refill int, who, kind, text, by string, to int64) {
	var n int
	t.get(&n, `SELECT COUNT(*) FROM posts WHERE refill=? AND who<>'them'`, refill)
	t.do(`INSERT INTO posts(refill,who,kind,text,key,reply_to,sent,at,by) VALUES(?,?,?,?,?,?,0,?,?)`, refill, who, kind, text, fmt.Sprintf("g%d-%d", refill, n+1), to, t.at, by)
}

// line keeps someone's words on one line. The model is given its facts, and
// who said what, a line at a time, so a new line could pass for one of those.
func line(s string) string { return strings.Join(strings.Fields(s), " ") }

// openGroup says hello when the first people have been messaged, and again if
// the group had closed and the search goes on.
func (t *tx) openGroup(r refill) {
	var last string
	if t.get(&last, `SELECT kind FROM posts WHERE refill=? AND kind IN ('open','close') ORDER BY id DESC LIMIT 1`, r.id); last != "open" {
		t.post(r.id, "arya", "open", fmt.Sprintf("Hello everyone, I'm Arya, an AI assistant for the store. Ask about the %s job here, and we can all read the answer. Pay, places and interviews are private, so those stay in your own chat.", r.role), "", 0)
	}
}

func (t *tx) closeGroup(r refill) {
	var n int
	if t.get(&n, `SELECT COUNT(*) FROM posts WHERE refill=?`, r.id); n > 0 {
		t.post(r.id, "arya", "close", "This group is closed now. I've written to each of you in your own chat. Thank you, everyone.", "", 0)
	}
}

// deliverPost sends the next post to everyone in the group.
func (e *Engine) deliverPost() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var id, refill int
	var key, kind string
	err := e.db.QueryRow(`SELECT id,refill,key,kind FROM posts WHERE sent=0 ORDER BY id LIMIT 1`).Scan(&id, &refill, &key, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	rows, err := e.rows(`SELECT id,person FROM convs WHERE refill=? AND state NOT IN `+left+` ORDER BY id`, refill)
	if err != nil {
		return false, err
	}
	var to []world.Member
	for _, r := range rows {
		to = append(to, world.Member{Conv: int(r["id"].(int64)), Person: int(r["person"].(int64))})
	}
	e.fail("before post")
	if err := e.w.Post(key, kind, to, e.ms()); err != nil {
		return false, err
	}
	e.fail("after post")
	return true, e.tx("posted", func(t *tx) error { t.do(`UPDATE posts SET sent=1 WHERE id=?`, id); return nil })
}

// ListenGroup reads the next thing said in the group and does what is needed.
func (e *Engine) ListenGroup(ctx context.Context) (bool, error) {
	in, err := e.w.Heard(e.ms(), 1)
	if err != nil || len(in) == 0 {
		return false, err
	}
	m := in[0]
	turn, err := e.groupTurn(m)
	if err != nil {
		return false, err
	}
	did := lang.ReadGroup(ctx, e.model, turn)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	err = e.tx("group", func(t *tx) error {
		c, _ := t.conv(m.Conv)
		r, ok := t.refill(`id=?`, c.refill)
		if !ok || r.status != "running" { // the group has closed
			return nil
		}
		if t.do(`INSERT OR IGNORE INTO posts(refill,conv,who,kind,text,key,sent,at,by) VALUES(?,?,'them',?,?,?,1,?,?)`, r.id, m.Conv, did.Do, m.Text, m.ID, t.at, did.By) == 0 {
			return nil
		}
		var id int64
		t.get(&id, `SELECT id FROM posts WHERE key=?`, m.ID)
		c.lang = lang.Tongue(m.Text, c.lang)
		f := groupFacts(r)
		f.Name = c.name
		switch did.Do {
		case "answer":
			by := did.By
			if did.Message == "" {
				f.Topics, by = did.Topics, ""
				did.Message = lang.Say(c.lang, "info", f)
			}
			t.post(r.id, "arya", "answer", did.Message, by, id)
		case "manager":
			t.post(r.id, "arya", "unknown", lang.Say(c.lang, "group_unknown", f), "", id)
			t.event("%s asked in the group: %s", c.name, m.Text)
		case "private":
			t.post(r.id, "arya", "private", lang.Say(c.lang, "group_private", f), "", id)
			var last string
			t.get(&last, `SELECT kind FROM messages WHERE conv=? ORDER BY id DESC LIMIT 1`, c.id)
			if c.state == "for_you" {
				t.event("%s wrote something personal in the group. Their chat is waiting for you.", c.name)
			} else if last != "from_group" { // asked already, and not answered yet
				t.say(r, c, "from_group")
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	if err := e.w.AckHeard(m.ID); err != nil {
		return false, err
	}
	e.fail("after group ack")
	return true, nil
}

// groupFacts are about the job, never about a person.
func groupFacts(r refill) lang.Facts {
	return lang.Facts{Role: r.role, Area: r.area, Shift: r.shift, Start: r.start_, Details: r.details, Pay: r.pay, Openings: r.openings}
}

func (e *Engine) groupTurn(m world.Reply) (out lang.GroupTurn, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	err = e.tx("group turn", func(t *tx) error {
		c, _ := t.conv(m.Conv)
		r, _ := t.refill(`id=?`, c.refill)
		out = lang.GroupTurn{Facts: groupFacts(r), Lang: c.lang, Text: m.Text}
		for _, s := range t.list(`SELECT x FROM (SELECT p.id,CASE p.who WHEN 'arya' THEN 'a'||p.text WHEN 'manager' THEN 'tStore manager: '||p.text ELSE 't'||c.name||': '||p.text END x FROM posts p LEFT JOIN convs v ON v.id=p.conv LEFT JOIN candidates c ON c.id=v.person WHERE p.refill=? AND p.key<>? ORDER BY p.id DESC LIMIT 6) ORDER BY id`, r.id, m.ID) {
			out.History = append(out.History, lang.Line{Them: s[0] == 't', Text: line(s[1:])})
		}
		return nil
	})
	return
}

// WriteInGroup posts for the manager, or, with a chat, as that person.
func (e *Engine) WriteInGroup(conv int, text string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tx("write in group", func(t *tx) error {
		r, ok := t.refill(active)
		var open int
		if t.get(&open, `SELECT COUNT(*) FROM posts WHERE refill=?`, r.id); !ok || r.status != "running" || open == 0 {
			return ErrOver
		}
		if conv != 0 {
			var person int
			if !t.get(&person, `SELECT person FROM convs WHERE id=? AND refill=? AND state NOT IN `+left, conv, r.id) {
				return ErrLeft
			}
			return e.w.Say(conv, person, text, t.at)
		}
		if n := lang.Amount(text); n > 0 && n != r.pay {
			return ErrPay
		}
		t.post(r.id, "manager", "manager", strings.TrimSpace(text), "you", 0)
		return nil
	})
}

var ErrLeft = errors.New("they aren't in this group any more")
