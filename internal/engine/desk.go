package engine

import (
	"fmt"
	"strings"

	"refill/internal/lang"
)

// list reads one text column.
func (t *tx) list(q string, a ...any) (out []string) {
	if t.err != nil {
		return
	}
	rows, err := t.Query(q, a...)
	if err != nil {
		t.err = err
		return
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if t.err = rows.Scan(&s); t.err != nil {
			return
		}
		out = append(out, s)
	}
	t.err = rows.Err()
	return
}

// lastRun is the last request for which people were messaged.
const lastRun = `id=(SELECT MAX(refill) FROM convs)`

// desk writes down, in plain sentences, everything Arya may tell the manager.
func (t *tx) desk(asked int) lang.Desk {
	d := lang.Desk{Phase: "none"}
	var b strings.Builder
	add := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	r, ok := t.refill(active)
	if !ok {
		r, ok = t.refill(lastRun)
	}
	terms := func() string {
		s := fmt.Sprintf("%d × %s in %s, %s, %s a month", r.openings, r.role, r.area, r.shift, lang.Rupees(r.pay))
		if r.start_ != "" {
			s += ", starting " + day(r.start_)
		}
		return s
	}
	switch {
	case !ok:
		add("There is no request yet. The manager can say who they need, how many and by when.")
	case r.status == "asking":
		d.Phase = "asking"
		var shown int
		t.get(&shown, `SELECT asked FROM refills WHERE id=?`, r.id)
		d.Shown = shown == 1 && r.role != "" && r.openings > 0 && r.day != ""
		if d.Shown {
			add("A request is ready but not started: %s. %s Nobody has been messaged. The manager must say yes first, and can still change the job, how many people, the day, the shift and the pay.", terms(), r.details)
		} else {
			add("A request is being put together. Job: %q. People: %d. Day: %q. Empty or 0 means they haven't said.", r.role, r.openings, r.day)
		}
	default:
		if r.status == "running" {
			d.Phase = "running"
			add("I'm filling this request: %s. %s", terms(), r.details)
		} else {
			add("The last request is over (%s): %s. A new one can start any time.", r.status, terms())
		}
		var held, all, open, no, silent int
		t.get(&held, `SELECT COUNT(*) FROM seats WHERE refill=? AND status IN ('held','hired')`, r.id)
		t.get(&all, `SELECT COUNT(*) FROM convs WHERE refill=?`, r.id)
		t.get(&open, `SELECT COUNT(*) FROM convs WHERE refill=? AND state IN ('asked','offered')`, r.id)
		t.get(&no, `SELECT COUNT(*) FROM convs WHERE refill=? AND state='no'`, r.id)
		t.get(&silent, `SELECT COUNT(*) FROM convs WHERE refill=? AND state='silent'`, r.id)
		var hired int
		t.get(&hired, `SELECT COUNT(*) FROM seats WHERE refill=? AND status='hired'`, r.id)
		add("%d of %d places are held or filled: %d hired, %d waiting for the manager's decision.", held, r.openings, hired, held-hired)
		for _, s := range t.list(`SELECT c.name||CASE s.status WHEN 'hired' THEN ' is hired' ELSE ' has a place, with a video interview on '||s.interview||'. The manager has not decided yet' END FROM seats s JOIN convs v ON v.id=s.conv JOIN candidates c ON c.id=v.person WHERE s.refill=? AND s.status IN ('held','hired') ORDER BY s.n`, r.id) {
			add("%s.", s)
		}
		for _, s := range t.list(`SELECT c.name||' has an extra interview on '||x.interview||', but no place is promised' FROM extras x JOIN convs v ON v.id=x.conv JOIN candidates c ON c.id=v.person WHERE x.refill=? ORDER BY v.since,v.id`, r.id) {
			add("%s.", s)
		}
		if left := r.extra - t.extras(r); left > 0 {
			add("%d more extra interviews will be booked, for the next people who say yes.", left)
		}
		if held > hired || t.extras(r) > 0 {
			add("Each interview has its own video room, with the person's resume beside the call. The manager opens it with \"Interview room\" on that person's card.")
		}
		if w := t.list(`SELECT c.name||': '||(p.data->>'headline')||COALESCE(', last job '||(p.data->>'$.jobs[0].title')||' at '||(p.data->>'$.jobs[0].place'),'') FROM convs v JOIN candidates c ON c.id=v.person JOIN resumes p ON p.person=c.id WHERE v.refill=? AND v.state IN ('held','extra','backup') ORDER BY v.state='backup',v.since,v.id LIMIT 8`, r.id); len(w) > 0 {
			add("From their resumes. %s.", strings.Join(w, ". "))
		}
		if w := t.list(`SELECT '"'||substr(replace(p.text,'"',''),1,70)||'"' FROM posts p WHERE p.refill=? AND p.who='them' AND p.kind IN ('answer','manager') ORDER BY p.id DESC LIMIT 4`, r.id); len(w) > 0 {
			add("There is a group chat with everyone who was messaged. The manager can write in it under Everyone. Questions asked there: %s.", line(strings.Join(w, ", ")))
		}
		add("%d people were messaged: %d still to answer, %d said no, %d never replied.", all, open, no, silent)
		if w := t.list(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=? AND v.state='backup' ORDER BY v.since,v.id`, r.id); len(w) > 0 {
			add("%d on the waiting list, in order: %s.", len(w), strings.Join(w, ", "))
		}
		if w := t.list(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=? AND v.state='for_you' ORDER BY v.id`, r.id); len(w) > 0 {
			add("Waiting for the manager to write to them: %s.", strings.Join(w, ", "))
		}
		if w := t.list(`SELECT c.name||' can''t come any more' FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=? AND v.state='cancelled'`, r.id); len(w) > 0 {
			add("%s.", strings.Join(w, ". "))
		}
		if w := t.list(`SELECT '"'||substr(replace(m.text,'"',''),1,70)||'"' FROM messages m JOIN convs v ON v.id=m.conv WHERE v.refill=? AND v.state='no' AND m.dir='in' AND m.kind IN ('no','ask_pay') GROUP BY m.text ORDER BY COUNT(*) DESC, MAX(m.id) DESC LIMIT 8`, r.id); len(w) > 0 {
			add("What people who said no wrote: %s.", line(strings.Join(w, ", ")))
		}
	}
	for _, s := range t.list(`SELECT c.name||' asks for '||a.pay||' rupees a month, which is '||(a.pay-r.pay)||' more than the job pays' FROM approvals a JOIN convs v ON v.id=a.conv JOIN refills r ON r.id=v.refill JOIN candidates c ON c.id=v.person WHERE a.status='pending'`) {
		add("Pay question for the manager to answer: %s.", s)
	}
	var n int
	d.PayAsk = t.get(&n, `SELECT 1 FROM approvals WHERE id=? AND status='pending'`, asked)
	d.Status = strings.TrimSpace(b.String())
	d.Held = t.list(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=? AND v.state='held' ORDER BY v.since,v.id`, r.id)
	d.Extra = t.list(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=? AND v.state='extra' ORDER BY v.since,v.id`, r.id)
	d.Waiting = t.list(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=? AND v.state='backup' ORDER BY v.since,v.id`, r.id)
	d.Hired = t.list(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=? AND v.state='hired' ORDER BY v.id`, r.id)
	d.People = t.list(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=?`, r.id)
	for _, s := range t.list(`SELECT dir||text FROM (SELECT id,dir,text FROM manager ORDER BY id DESC LIMIT 9) ORDER BY id`) {
		them := strings.HasPrefix(s, "in")
		d.History = append(d.History, lang.Line{Them: them, Text: strings.TrimPrefix(strings.TrimPrefix(s, "in"), "out")})
	}
	return d
}

func (t *tx) hired(r refill) []string {
	return t.list(`SELECT c.name FROM seats s JOIN convs v ON v.id=s.conv JOIN candidates c ON c.id=v.person WHERE s.refill=? AND s.status='hired' ORDER BY s.n`, r.id)
}

// brief is the plain answer when Arya has no words of her own that are safe.
func (t *tx) brief(r refill, running bool) string {
	if r.status == "asking" && r.role != "" && r.openings > 0 && r.day != "" {
		return "Nobody has been messaged yet. Say \"yes\" to start, or \"cancel the request\" to drop it. Or tell me what to change."
	}
	if last, ok := t.refill(lastRun); !running && ok {
		if who := t.hired(last); len(who) > 0 {
			return fmt.Sprintf("Last time you hired %s, starting %s. Tell me when you need someone else: the job, how many, and by when.", and(who), day(last.start_))
		}
	}
	if !running {
		return "Tell me who you need, how many, and by when."
	}
	var held, wait, open int
	t.get(&held, `SELECT COUNT(*) FROM seats WHERE refill=? AND status IN ('held','hired')`, r.id)
	t.get(&wait, `SELECT COUNT(*) FROM convs WHERE refill=? AND state='backup'`, r.id)
	t.get(&open, `SELECT COUNT(*) FROM convs WHERE refill=? AND state IN ('asked','offered')`, r.id)
	return fmt.Sprintf("So far: %d of %d places held or filled, %d on the waiting list, %d still to answer. You can tell me to interview more people, or to hire or cancel someone by name.", held, r.openings, wait, open)
}
