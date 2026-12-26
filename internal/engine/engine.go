// Package engine fills positions. Everything it knows is in SQLite, and every
// step is one transaction, so it can be killed at any moment and carry on.
//
// Messages leave through an outbox: a step writes the message in the same
// transaction as the decision behind it, and a later step delivers it with a
// key that makes a repeat harmless. Replies come in the same way round: they
// are applied once by their ID, then acknowledged.
package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"refill/internal/lang"
	"refill/internal/world"

	_ "modernc.org/sqlite"
)

const (
	hour      = 60 * world.Minute
	waveSize  = 40
	payAboveX = 125 // the manager is asked only up to this percent of the pay
)

type Engine struct {
	mu      sync.Mutex
	hearing sync.Mutex
	db      *sql.DB
	w       *world.World
	model   lang.Model
	scale   int64
	now     func() time.Time
	// Base is the address people reach this server at, for links in messages.
	Base string
	// Fail is called around every commit and delivery. Tests crash in it.
	Fail func(point string)
}

const schema = `
CREATE TABLE IF NOT EXISTS meta(k TEXT PRIMARY KEY, v INT);
CREATE TABLE IF NOT EXISTS candidates(id INTEGER PRIMARY KEY, name TEXT, lang TEXT, role TEXT, area TEXT, shift TEXT, km INT, last_pay INT);
CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY, role TEXT, area TEXT, shift TEXT, shift_kind TEXT, pay INT, openings INT, max_km INT, at TEXT, details TEXT);
CREATE TABLE IF NOT EXISTS refills(id INTEGER PRIMARY KEY, status TEXT, role TEXT, area TEXT, shift TEXT, shift_kind TEXT, pay INT, openings INT, max_km INT, day TEXT, start TEXT, asked INT DEFAULT 0, told_empty INT DEFAULT 0, created INT, held_at INT, details TEXT DEFAULT '');
CREATE UNIQUE INDEX IF NOT EXISTS one_active ON refills((1)) WHERE status IN ('asking','running');
CREATE TABLE IF NOT EXISTS convs(id INTEGER PRIMARY KEY, refill INT, person INT, state TEXT, pay INT, why TEXT DEFAULT '', nudged INT DEFAULT 0, unclear INT DEFAULT 0, refused INT DEFAULT 0, since INT, due INT DEFAULT 0, UNIQUE(refill,person));
CREATE TABLE IF NOT EXISTS seats(refill INT, n INT, conv INT UNIQUE, status TEXT DEFAULT 'open', interview TEXT, PRIMARY KEY(refill,n), UNIQUE(refill,interview), CHECK((status='open')=(conv IS NULL)));
CREATE TABLE IF NOT EXISTS approvals(id INTEGER PRIMARY KEY, conv INT, pay INT, status TEXT DEFAULT 'pending', due INT);
CREATE TABLE IF NOT EXISTS messages(id INTEGER PRIMARY KEY, conv INT, dir TEXT, kind TEXT, text TEXT, pay INT, key TEXT UNIQUE, sent INT, at INT, by TEXT DEFAULT '');
CREATE INDEX IF NOT EXISTS unsent ON messages(id) WHERE sent=0;
CREATE TABLE IF NOT EXISTS manager(id INTEGER PRIMARY KEY, dir TEXT, text TEXT, at INT);
CREATE TABLE IF NOT EXISTS resumes(person INTEGER PRIMARY KEY, data TEXT);
CREATE TABLE IF NOT EXISTS extras(conv INTEGER PRIMARY KEY, refill INT, interview TEXT, UNIQUE(refill,interview));
CREATE TABLE IF NOT EXISTS posts(id INTEGER PRIMARY KEY, refill INT, conv INT DEFAULT 0, who TEXT, kind TEXT, text TEXT, key TEXT UNIQUE, reply_to INT DEFAULT 0, sent INT, at INT, by TEXT DEFAULT '');
CREATE TABLE IF NOT EXISTS rooms(conv INTEGER PRIMARY KEY, key TEXT UNIQUE);
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY, at INT, text TEXT);`

func Open(path string, w *world.World, m lang.Model, scale int64, now func() time.Time) (*Engine, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous("+world.Sync+")&_pragma=busy_timeout(5000)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	// Added later, so older data may not have it.
	if _, err := db.Exec(`ALTER TABLE refills ADD COLUMN extra INT DEFAULT 0`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, err
	}
	e := &Engine{db: db, w: w, model: m, scale: scale, now: now}
	err = e.tx("open", func(t *tx) error {
		var n int
		t.get(&n, `SELECT COUNT(*) FROM candidates`)
		if n == 0 {
			// Only what an employer would know goes in; never private limits.
			for _, p := range world.People(w.Seed()) {
				t.do(`INSERT INTO candidates VALUES(?,?,?,?,?,?,?,?)`, p.ID, p.Name, p.Lang, p.Role, p.Area, p.Shift, p.Km, p.LastPay)
			}
			t.do(`INSERT INTO jobs(role,area,shift,shift_kind,pay,openings,max_km,at,details) VALUES
('Sales Associate','Whitefield','10 am to 7 pm','day',22000,3,25,'12 Nov','One weekly off, on a weekday, not Sunday. PF and ESI are deducted from the pay. No cab. No experience needed. The work is mostly standing.'),
('Delivery Executive','Whitefield','9 am to 6 pm','day',21000,4,25,'3 Nov','One weekly off, on a weekday. PF and ESI are deducted from the pay. Own two-wheeler and licence needed. Fuel is paid separately.'),
('Warehouse Associate','Whitefield','8 am to 5 pm','day',20000,5,25,'28 Oct','One weekly off, on Sunday. PF and ESI are deducted from the pay. No cab. No experience needed. The work involves lifting boxes.')`)
		}
		e.resumes(t, now())
		var last string
		if t.get(&last, `SELECT dir FROM manager ORDER BY id DESC LIMIT 1`); last == "in" {
			t.tell("I was restarted before I could answer that. Please say it again.")
		}
		t.do(`INSERT INTO meta VALUES('starts',1) ON CONFLICT(k) DO UPDATE SET v=v+1`)
		return nil
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return e, nil
}

func (e *Engine) Close() error { return e.db.Close() }

func (e *Engine) fail(p string) {
	if e.Fail != nil {
		e.Fail(p)
	}
}

func (e *Engine) ms() int64 { return e.now().UnixMilli() }

// tx keeps the first error, so steps read as plain statements.
type tx struct {
	*sql.Tx
	err  error
	at   int64
	base string
}

func (t *tx) do(q string, a ...any) int64 {
	if t.err != nil {
		return 0
	}
	r, err := t.Exec(q, a...)
	if err != nil {
		t.err = err
		return 0
	}
	n, _ := r.RowsAffected()
	return n
}

// get reads one value and says whether there was a row.
func (t *tx) get(dst any, q string, a ...any) bool {
	if t.err != nil {
		return false
	}
	err := t.QueryRow(q, a...).Scan(dst)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.err = err
	}
	return err == nil
}

func (t *tx) event(f string, a ...any) {
	t.do(`INSERT INTO events(at,text) VALUES(?,?)`, t.at, fmt.Sprintf(f, a...))
}

func (t *tx) tell(f string, a ...any) {
	t.do(`INSERT INTO manager(dir,text,at) VALUES('out',?,?)`, fmt.Sprintf(f, a...), t.at)
}

func (e *Engine) tx(name string, f func(*tx) error) error {
	s, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer s.Rollback()
	t := &tx{Tx: s, at: e.ms(), base: e.Base}
	if err := f(t); err != nil {
		return err
	}
	if t.err != nil {
		return fmt.Errorf("%s: %w", name, t.err)
	}
	e.fail("before commit " + name)
	if err := s.Commit(); err != nil {
		return err
	}
	e.fail("after commit " + name)
	return nil
}

type refill struct {
	id, pay, openings, maxKm, extra                            int
	status, role, area, shift, shiftKind, day, start_, details string
}

func (t *tx) refill(where string, a ...any) (r refill, ok bool) {
	if t.err != nil {
		return
	}
	err := t.QueryRow(`SELECT id,pay,openings,max_km,extra,status,role,area,shift,shift_kind,day,start,details FROM refills WHERE `+where, a...).
		Scan(&r.id, &r.pay, &r.openings, &r.maxKm, &r.extra, &r.status, &r.role, &r.area, &r.shift, &r.shiftKind, &r.day, &r.start_, &r.details)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.err = err
	}
	return r, err == nil
}

const active = `status IN ('asking','running')`

type conv struct {
	id, refill, person, pay, nudged, unclear, refused int
	state, name, lang                                 string
}

func (t *tx) conv(id int) (c conv, ok bool) {
	if t.err != nil {
		return
	}
	err := t.QueryRow(`SELECT v.id,v.refill,v.person,v.pay,v.nudged,v.unclear,v.refused,v.state,c.name,c.lang FROM convs v JOIN candidates c ON c.id=v.person WHERE v.id=?`, id).
		Scan(&c.id, &c.refill, &c.person, &c.pay, &c.nudged, &c.unclear, &c.refused, &c.state, &c.name, &c.lang)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.err = err
	}
	return c, err == nil
}

// asking means they want higher pay and it isn't settled.
func (c conv) asking() bool { return c.state == "wants_more" || c.state == "approval" }

// talking means a yes from them now would count. People may come back after
// saying no, or after going quiet.
func (c conv) talking() bool {
	switch c.state {
	case "asked", "offered", "silent", "no", "cancelled", "closed":
		return true
	}
	return false
}

// open is the state an unsettled chat goes on in.
func (c conv) open() string {
	if c.state == "offered" || !c.talking() {
		return c.state
	}
	return "asked"
}

func (e *Engine) set(t *tx, c conv, state, why string, wait int64) {
	due := int64(0)
	if wait > 0 {
		due = t.at + wait/e.scale
	}
	t.do(`UPDATE convs SET state=?,why=?,due=?,since=? WHERE id=?`, state, why, due, t.at, c.id)
}

// say queues a message in this transaction. It leaves later, once.
// Anything that binds the store has fixed words.
func (t *tx) say(r refill, c conv, kind string, topics ...string) {
	f := t.facts(r, c)
	f.Topics = topics
	t.send(c, kind, lang.Say(c.lang, kind, f), "")
}

func (t *tx) facts(r refill, c conv) lang.Facts {
	var interview string
	t.get(&interview, `SELECT interview FROM seats WHERE conv=? AND interview IS NOT NULL UNION ALL SELECT interview FROM extras WHERE conv=?`, c.id, c.id)
	return lang.Facts{Name: c.name, Role: r.role, Area: r.area, Shift: r.shift, Start: r.start_, Details: r.details, Interview: interview, Room: t.room(c.id), Pay: c.pay, Openings: r.openings}
}

func (t *tx) send(c conv, kind, text, by string) {
	var n int
	t.get(&n, `SELECT COUNT(*) FROM messages WHERE conv=? AND dir='out'`, c.id)
	t.do(`INSERT INTO messages(conv,dir,kind,text,pay,key,sent,at,by) VALUES(?,'out',?,?,?,?,0,?,?)`, c.id, kind, text, c.pay, fmt.Sprintf("c%d-%d", c.id, n+1), t.at, by)
}

// Step does one piece of work and says whether there was any. Simulated runs
// use it, one step at a time. The live server runs Work and Listen side by
// side instead.
func (e *Engine) Step(ctx context.Context) (bool, error) {
	if ok, err := e.Work(); ok || err != nil {
		return ok, err
	}
	if ok, err := e.Listen(ctx); ok || err != nil {
		return ok, err
	}
	return e.ListenGroup(ctx)
}

// Work sends what is waiting to go and makes the next decision. It never
// waits for a model, so slow reading can't hold up a decision.
func (e *Engine) Work() (did bool, err error) {
	if ok, err := e.deliver(); ok || err != nil {
		return ok, err
	}
	if ok, err := e.deliverPost(); ok || err != nil {
		return ok, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var busy bool
	now := e.ms()
	if err := e.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM refills WHERE status='running') OR EXISTS(SELECT 1 FROM convs WHERE due>0 AND due<=?) OR EXISTS(SELECT 1 FROM approvals WHERE status='pending' AND due<=?)`, now, now).Scan(&busy); err != nil || !busy {
		return false, err
	}
	err = e.tx("plan", func(t *tx) error {
		did = e.plan(t) || e.timeouts(t)
		return nil
	})
	return did, err
}

func (e *Engine) deliver() (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var id int
	var m world.Message
	err := e.db.QueryRow(`SELECT m.id,m.key,m.conv,v.person,m.kind,m.text,m.pay FROM messages m JOIN convs v ON v.id=m.conv WHERE m.sent=0 ORDER BY m.id LIMIT 1`).
		Scan(&id, &m.Key, &m.Conv, &m.Person, &m.Kind, &m.Text, &m.Pay)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	e.fail("before delivery")
	if err := e.w.Deliver(m, e.ms()); err != nil {
		return false, err
	}
	e.fail("after delivery")
	return true, e.tx("sent", func(t *tx) error { t.do(`UPDATE messages SET sent=1 WHERE id=?`, id); return nil })
}

// Listen reads replies that have arrived and applies them.
func (e *Engine) Listen(ctx context.Context) (bool, error) {
	in, err := e.w.Inbox(e.ms(), 4)
	if err != nil || len(in) == 0 {
		return false, err
	}
	// Reading may be slow if it needs a model, so it is done side by side and
	// outside the lock. Losing it in a crash costs nothing: it is read again.
	read := make([]lang.Reply, len(in))
	var wg sync.WaitGroup
	for i, m := range in {
		turn, err := e.turn(m)
		if err != nil {
			return false, err
		}
		wg.Go(func() { read[i] = lang.Read(ctx, e.model, turn) })
	}
	wg.Wait()
	if ctx.Err() != nil { // stopping: the replies are still in the inbox
		return false, ctx.Err()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, m := range in {
		err := e.tx("reply", func(t *tx) error {
			if t.do(`INSERT OR IGNORE INTO messages(conv,dir,kind,text,pay,key,sent,at,by) VALUES(?,'in',?,?,0,?,1,?,?)`, m.Conv, string(read[i].Intent), m.Text, m.ID, t.at, read[i].By) == 1 {
				e.apply(t, m.Conv, m.Text, read[i])
			}
			return nil
		})
		if err != nil {
			return false, err
		}
		if err := e.w.Ack(m.ID); err != nil {
			return false, err
		}
		e.fail("after ack")
	}
	return true, nil
}

// turn gathers what the agent may see: the job and this one chat.
func (e *Engine) turn(m world.Reply) (out lang.Turn, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.db.Begin()
	if err != nil {
		return out, err
	}
	defer s.Rollback()
	t := &tx{Tx: s, base: e.Base}
	c, _ := t.conv(m.Conv)
	r, _ := t.refill(`id=?`, c.refill)
	if c.asking() {
		c.pay = r.pay // what they asked for isn't the pay
	}
	out = lang.Turn{Facts: t.facts(r, c), Lang: c.lang, State: c.state}
	if t.err != nil {
		return out, t.err
	}
	rows, err := s.Query(`SELECT dir,CASE kind WHEN 'manager' THEN '(The store manager wrote this) '||text ELSE text END FROM (SELECT id,dir,kind,text FROM messages WHERE conv=? AND key<>? ORDER BY id DESC LIMIT 6) ORDER BY id`, m.Conv, m.ID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var dir, text string
		if err := rows.Scan(&dir, &text); err != nil {
			return out, err
		}
		out.History = append(out.History, lang.Line{Them: dir == "in", Text: text})
	}
	out.History = append(out.History, lang.Line{Them: true, Text: m.Text})
	return out, rows.Err()
}

func (t *tx) free(c conv) {
	t.do(`UPDATE seats SET conv=NULL,status='open',interview=NULL WHERE conv=?`, c.id)
	t.do(`DELETE FROM extras WHERE conv=?`, c.id)
	t.do(`DELETE FROM rooms WHERE conv=?`, c.id)
	t.do(`UPDATE approvals SET status='dropped' WHERE conv=? AND status='pending'`, c.id)
}

func (e *Engine) apply(t *tx, id int, text string, in lang.Reply) {
	c, ok := t.conv(id)
	if !ok {
		return
	}
	now := lang.Tongue(text, c.lang)
	r, _ := t.refill(`id=?`, c.refill)
	over := r.status == "filled"
	if over && c.state == "hired" && (in.Intent == lang.Cancel || in.Intent == lang.No) {
		// The job was done, and someone hired can't start. Look again.
		var busy int
		if t.get(&busy, `SELECT COUNT(*) FROM refills WHERE `+active); busy == 0 {
			t.do(`UPDATE refills SET status='running' WHERE id=?`, r.id)
			r.status = "running"
			t.tell("%s can't start after all. I'm looking for someone else.", c.name)
		} else {
			t.tell("%s can't start after all. Tell me when you want me to look for someone else.", c.name)
		}
	} else if r.status != "running" {
		if c.state == "hired" && (in.Intent == lang.Question || in.Intent == lang.Unclear && len(in.Topics) > 0) {
			e.answer(t, r, c, "info", in)
		}
		return
	}
	if c.state == "released" {
		if in.Intent != lang.No && in.Intent != lang.Cancel {
			t.say(r, c, "released")
		}
		return
	}
	if c.lang != now {
		c.lang = now // answer in the language they write
		t.do(`UPDATE candidates SET lang=? WHERE id=?`, now, c.person)
	}
	wanted := c.pay
	if c.asking() {
		c.pay = r.pay
	}
	talking := c.talking()
	switch in.Intent {
	case lang.Cancel, lang.No:
		switch c.state {
		case "held", "hired":
			t.free(c)
			e.set(t, c, "cancelled", "can no longer come", 0)
			t.event("%s can't come any more. The place is open again.", c.name)
			if r.status == "running" && !over {
				t.tell("%s can't come any more. I'm looking for someone else.", c.name)
			}
		case "extra":
			t.free(c)
			e.set(t, c, "cancelled", "can no longer come", 0)
			t.tell("%s can't come to the extra interview.", c.name)
		case "asked", "offered", "backup", "wants_more", "approval", "for_you", "silent":
			t.free(c)
			e.set(t, c, "no", "said no", 0)
		default:
			return
		}
		t.say(r, c, "bye")
	case lang.Yes:
		if c.asking() { // they'll take the usual pay after all
			t.do(`UPDATE convs SET pay=? WHERE id=?`, r.pay, c.id)
			var asked int
			if t.get(&asked, `SELECT id FROM approvals WHERE conv=? AND status='pending'`, c.id) {
				t.tell("%s will take the usual %s after all, so you needn't answer that.", c.name, lang.Rupees(r.pay))
			}
			t.do(`UPDATE approvals SET status='dropped' WHERE conv=? AND status='pending'`, c.id)
		}
		if talking || c.asking() {
			e.hold(t, r, c)
		}
	case lang.AskPay:
		if c.asking() && in.Pay == wanted {
			t.say(r, c, "checking")
			return
		}
		if !talking && !c.asking() {
			if c.state != "for_you" { // they have already agreed on the pay
				t.say(r, c, "info", "pay")
				t.event("%s now asks for %s. Their agreed pay is %s.", c.name, lang.Rupees(in.Pay), lang.Rupees(c.pay))
			}
			return
		}
		t.free(c)
		if c.refused == 1 || in.Pay*100 > r.pay*payAboveX {
			e.set(t, c, "no", "pay "+lang.Rupees(in.Pay), 0)
			t.say(r, c, "bye")
			return
		}
		t.do(`UPDATE convs SET pay=? WHERE id=?`, in.Pay, c.id)
		c.pay = r.pay
		e.set(t, c, "wants_more", "asks for "+lang.Rupees(in.Pay), 0)
		t.say(r, c, "checking")
	case lang.Question:
		if talking {
			e.set(t, c, c.open(), "asked a question", 4*hour)
			e.answer(t, r, c, "answer", in)
		} else if c.state != "for_you" {
			e.answer(t, r, c, "info", in)
		}
	case lang.Later:
		if talking {
			e.set(t, c, c.open(), "thinking about it", 8*hour)
		}
		if c.state != "for_you" {
			t.say(r, c, "wait")
		}
	case lang.HandOver:
		talking = talking || c.asking()
		if talking {
			t.free(c)
			e.set(t, c, "for_you", "wants a person", 0)
		}
		if c.state != "for_you" {
			t.say(r, c, "handover")
			t.event("%s wants a person. Their chat is waiting for you.", c.name)
		}
	case lang.Unclear:
		if !talking {
			if (in.Message != "" || len(in.Topics) > 0) && c.state != "for_you" {
				e.answer(t, r, c, "info", in)
			}
			return
		}
		if c.unclear > 0 {
			t.free(c)
			e.set(t, c, "for_you", "a person should read this", 0)
			t.say(r, c, "handover")
			t.event("I can't tell what %s means, so I'm leaving it for you.", c.name)
			return
		}
		t.do(`UPDATE convs SET unclear=1 WHERE id=?`, c.id)
		e.set(t, c, c.open(), "asked again", 4*hour)
		e.answer(t, r, c, "clarify", in)
	}
}

// answer sends the agent's own words when it has any that passed the checks.
func (e *Engine) answer(t *tx, r refill, c conv, kind string, in lang.Reply) {
	if in.Message != "" {
		t.send(c, kind, in.Message, in.By)
		return
	}
	t.say(r, c, kind, in.Topics...)
}

// hold gives this person a place if one is free, in the same transaction that
// queues the message saying so. A place row can name only one person.
func (e *Engine) hold(t *tx, r refill, c conv) {
	seat, waiting := 0, 0
	t.get(&waiting, `SELECT COUNT(*) FROM convs WHERE refill=? AND state IN ('backup','extra')`, r.id)
	// A place kept for this person is theirs. Otherwise they may take an open
	// one, unless others are already waiting: then the list goes first.
	if !t.get(&seat, `SELECT n FROM seats WHERE conv=?`, c.id) &&
		(waiting > 0 || !t.get(&seat, `SELECT n FROM seats WHERE refill=? AND status='open' ORDER BY n LIMIT 1`, r.id)) {
		t.get(&waiting, `SELECT COUNT(*) FROM convs WHERE refill=? AND state='backup'`, r.id)
		if waiting >= 2*r.openings {
			e.set(t, c, "closed", "places filled", 0)
			t.say(r, c, "closed")
			return
		}
		e.set(t, c, "backup", "waiting list", 0)
		t.say(r, c, "backup")
		return
	}
	slot := e.slot(t, r)
	t.do(`UPDATE seats SET conv=?,status='held',interview=? WHERE refill=? AND n=?`, c.id, slot, r.id, seat)
	t.newRoom(c.id)
	e.set(t, c, "held", "interview "+slot, 0)
	t.say(r, c, "confirm")
	t.event("Place %d held for %s, interview %s.", seat, c.name, slot)
	var open int
	if t.get(&open, `SELECT COUNT(*) FROM seats WHERE refill=? AND status NOT IN ('held','hired')`, r.id); open == 0 {
		t.do(`UPDATE refills SET held_at=? WHERE id=? AND held_at IS NULL`, t.at, r.id)
		var before int
		t.get(&before, `SELECT COUNT(*) FROM convs WHERE refill=? AND state IN ('cancelled','released')`, r.id)
		names := t.list(`SELECT c.name||', '||s.interview FROM seats s JOIN convs v ON v.id=s.conv JOIN candidates c ON c.id=v.person WHERE s.refill=? AND s.status='held' ORDER BY s.n`, r.id)
		switch {
		case before > 0:
			t.tell("%s has taken the open place. Interview %s.", c.name, slot)
		case r.openings == 1:
			t.tell("The interview is booked: %s. It has a video room, with their resume. You decide if they're hired.", names[0])
		default:
			t.tell("Every place has someone. Interviews: %s. Each has a video room, with their resume. You decide who is hired.", strings.Join(names, "; "))
		}
	}
}

// slot is the next free interview time.
func (e *Engine) slot(t *tx, r refill) string {
	for _, s := range e.slots(r) {
		var n int
		if t.get(&n, `SELECT (SELECT COUNT(*) FROM seats WHERE refill=? AND interview=?)+(SELECT COUNT(*) FROM extras WHERE refill=? AND interview=?)`, r.id, s, r.id, s); n == 0 {
			return s
		}
	}
	return ""
}

// day drops the year from a stored date.
func day(s string) string { return s[:max(0, strings.LastIndex(s, " "))] }

// slots are the times an interview can be, best first: on the hour before the
// day they start, then closer together, then later. None is less than half an
// hour away. There are always more of them than people, because running out
// would stop everything else too.
func (e *Engine) slots(r refill) (out []string) {
	soonest := e.now().Add(30 * time.Minute)
	on := func(d time.Time, h, m int) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, d.Location())
	}
	add := func(from, to time.Time, mins ...int) {
		for _, m := range mins {
			for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
				for h := 11; h <= 18; h++ {
					if at := on(d, h, m); !at.Before(soonest) {
						out = append(out, at.Format("Mon 2 Jan, 15:04"))
					}
				}
			}
		}
	}
	today := on(e.now(), 0, 0)
	from := today.AddDate(0, 0, 1)
	to, err := time.ParseInLocation("Mon 2 Jan 2006", r.start_, e.now().Location())
	if err != nil || !from.Before(to) { // they start tomorrow, so it has to be today
		from, to = today, from
	}
	add(from, to, 0, 30, 15, 45)
	add(to, to.AddDate(0, 0, 7), 0, 30)
	return
}

func (e *Engine) timeouts(t *tx) bool {
	var id int
	if t.get(&id, `SELECT id FROM approvals WHERE status='pending' AND due<=? ORDER BY id LIMIT 1`, t.at) {
		e.settle(t, id, false, "no answer from you in time")
		return true
	}
	// Someone whose reply has arrived but isn't read yet is not late.
	unread, err := e.w.Unread(t.at)
	if err != nil {
		t.err = err
		return false
	}
	rows, err := t.Query(`SELECT id FROM convs WHERE due>0 AND due<=? ORDER BY due,id`, t.at)
	if err != nil {
		t.err = err
		return false
	}
	for id = 0; rows.Next(); {
		var c int
		if t.err = rows.Scan(&c); t.err != nil {
			break
		}
		if !unread[c] {
			id = c
			break
		}
	}
	rows.Close()
	if id == 0 || t.err != nil {
		return false
	}
	c, _ := t.conv(id)
	r, _ := t.refill(`id=?`, c.refill)
	if c.state == "asked" && c.nudged == 0 {
		t.do(`UPDATE convs SET nudged=1 WHERE id=?`, id)
		e.set(t, c, "asked", "reminded once", 3*hour)
		t.say(r, c, "nudge")
		return true
	}
	t.free(c)
	e.set(t, c, "silent", "no reply", 0)
	return true
}

// plan makes at most one decision. It looks only at stored state, so it does
// not matter who called it or what happened before a crash.
func (e *Engine) plan(t *tx) bool {
	r, ok := t.refill(`status='running'`)
	if !ok {
		return false
	}
	var hired int
	if t.get(&hired, `SELECT COUNT(*) FROM seats WHERE refill=? AND status='hired'`, r.id); hired == r.openings {
		e.finish(t, r, "filled")
		if r.openings == 1 {
			t.tell("The position is filled. They start on %s.", day(r.start_))
		} else {
			all := fmt.Sprintf("All %d", r.openings)
			if r.openings == 2 {
				all = "Both"
			}
			t.tell("%s positions are filled. They start on %s.", all, day(r.start_))
		}
		return true
	}
	var seat, id int
	if !t.get(&seat, `SELECT n FROM seats WHERE refill=? AND status='open' ORDER BY n LIMIT 1`, r.id) {
		return e.planExtra(t, r)
	}
	// Someone with an extra interview already said yes and has a time, so an
	// open place is theirs first.
	if t.get(&id, `SELECT x.conv FROM extras x JOIN convs v ON v.id=x.conv WHERE x.refill=? AND v.state='extra' ORDER BY v.since,v.id LIMIT 1`, r.id) {
		c, _ := t.conv(id)
		var slot string
		t.get(&slot, `SELECT interview FROM extras WHERE conv=?`, id)
		t.do(`DELETE FROM extras WHERE conv=?`, id)
		t.do(`UPDATE refills SET extra=MAX(extra-1,0) WHERE id=?`, r.id)
		t.do(`UPDATE seats SET conv=?,status='held',interview=? WHERE refill=? AND n=?`, id, slot, r.id, seat)
		e.set(t, c, "held", "interview "+slot, 0)
		t.say(r, c, "confirm")
		t.tell("%s now has the open place. Their interview is still %s.", c.name, slot)
		return true
	}
	if t.get(&id, `SELECT id FROM convs WHERE refill=? AND state='backup' ORDER BY since,id LIMIT 1`, r.id) {
		c, _ := t.conv(id)
		t.do(`UPDATE seats SET conv=?,status='offered' WHERE refill=? AND n=?`, id, r.id, seat)
		e.set(t, c, "offered", "asked if still free", 3*hour)
		t.say(r, c, "promote")
		t.event("%s is next on the waiting list, so I asked them.", c.name)
		return true
	}
	// One question to the manager at a time. The place is kept meanwhile.
	var pending int
	t.get(&pending, `SELECT COUNT(*) FROM approvals a JOIN convs v ON v.id=a.conv WHERE v.refill=? AND a.status='pending'`, r.id)
	if pending == 0 && t.get(&id, `SELECT id FROM convs WHERE refill=? AND state='wants_more' ORDER BY since,id LIMIT 1`, r.id) {
		c, _ := t.conv(id)
		t.do(`UPDATE seats SET conv=?,status='waiting' WHERE refill=? AND n=?`, id, r.id, seat)
		t.do(`INSERT INTO approvals(conv,pay,due) VALUES(?,?,?)`, id, c.pay, t.at+24*hour/e.scale)
		e.set(t, c, "approval", "waiting for you: "+lang.Rupees(c.pay), 0)
		t.tell("%s would come for %s. The job pays %s. Shall I agree?", c.name, lang.Rupees(c.pay), lang.Rupees(r.pay))
		return true
	}
	var live int
	t.get(&live, `SELECT COUNT(*) FROM convs WHERE refill=? AND state IN ('asked','offered','approval','wants_more')`, r.id)
	if live > 0 {
		return false
	}
	if n := e.wave(t, r); n > 0 {
		return true
	}
	if t.do(`UPDATE refills SET told_empty=1 WHERE id=? AND told_empty=0`, r.id) == 1 {
		t.tell("I've asked everyone suitable on your bench and still have a place open. You could raise the pay or post the job.")
		return true
	}
	return false
}

// wave messages the next people. The rules are plain: same role, a shift they
// work, close enough, and a last pay the job can match; nearest first.
func (e *Engine) wave(t *tx, r refill) int {
	n := t.do(`INSERT INTO convs(refill,person,state,pay,since,due)
SELECT ?,id,'asked',?,?,? FROM candidates WHERE role=? AND shift IN ('any',?) AND km<=? AND last_pay<=? AND id NOT IN (SELECT person FROM convs WHERE refill=? OR state='hired')
ORDER BY km,id LIMIT ?`, r.id, r.pay, t.at, t.at+4*hour/e.scale, r.role, r.shiftKind, r.maxKm, r.pay, r.id, waveSize)
	if n == 0 || t.err != nil {
		return 0
	}
	rows, err := t.Query(`SELECT id FROM convs WHERE refill=? AND state='asked' AND id NOT IN (SELECT conv FROM messages) ORDER BY id`, r.id)
	if err != nil {
		t.err = err
		return 0
	}
	var ids []int
	for rows.Next() {
		var id int
		if t.err = rows.Scan(&id); t.err != nil {
			break
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		c, _ := t.conv(id)
		t.say(r, c, "invite")
	}
	t.event("Messaging %d people from the bench at the same time.", n)
	t.openGroup(r)
	return int(n)
}

func (e *Engine) finish(t *tx, r refill, status string) {
	rows, err := t.Query(`SELECT id FROM convs WHERE refill=? AND (state IN ('asked','offered','backup','extra','wants_more','approval','for_you') OR (state='held' AND ?<>'filled'))`, r.id, status)
	if err != nil {
		t.err = err
		return
	}
	var ids []int
	for rows.Next() {
		var id int
		if t.err = rows.Scan(&id); t.err != nil {
			break
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		c, _ := t.conv(id)
		t.free(c)
		e.set(t, c, "closed", "places filled", 0)
		kind := "closed"
		if status != "filled" {
			kind = "released"
		}
		t.say(r, c, kind)
	}
	t.closeGroup(r)
	t.do(`UPDATE refills SET status=? WHERE id=?`, status, r.id)
}

func (e *Engine) settle(t *tx, id int, yes bool, why string) {
	var conv, pay int
	if err := t.QueryRow(`SELECT conv,pay FROM approvals WHERE id=? AND status='pending'`, id).Scan(&conv, &pay); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			t.err = err
		}
		return
	}
	c, _ := t.conv(conv)
	r, _ := t.refill(`id=?`, c.refill)
	if yes {
		t.do(`UPDATE approvals SET status='yes' WHERE id=?`, id)
		e.hold(t, r, c)
		return
	}
	t.do(`UPDATE approvals SET status='no' WHERE id=?`, id)
	t.free(c)
	t.do(`UPDATE convs SET pay=?,refused=1 WHERE id=?`, r.pay, conv)
	c.pay = r.pay
	e.set(t, c, "asked", "told "+lang.Rupees(r.pay)+" is the limit", 4*hour)
	t.say(r, c, "pay_no")
	t.event("Not agreed for %s (%s). I offered the usual pay.", c.name, why)
}

var (
	ErrGone = errors.New("that is already settled")
	ErrOver = errors.New("this request is over, so nobody would read that")
	ErrPay  = errors.New("pay can't be changed in a chat, so that nobody is told two figures. If they ask for more, Arya will ask you")
)

// Approve answers a pay question. pay must match what the manager was shown.
func (e *Engine) Approve(id, pay int, yes bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tx("approve", func(t *tx) error {
		var n int
		if !t.get(&n, `SELECT 1 FROM approvals WHERE id=? AND pay=? AND status='pending'`, id, pay) {
			return ErrGone
		}
		e.settle(t, id, yes, "you said no")
		return nil
	})
}

// letGo is the manager's no to someone.
func (e *Engine) letGo(t *tx, r refill, c conv) {
	if c.state == "extra" {
		t.do(`UPDATE refills SET extra=MAX(extra-1,0) WHERE id=?`, r.id)
	}
	t.free(c)
	e.set(t, c, "released", "not this time", 0)
	t.say(r, c, "released")
}

// hire gives someone their place for good. Someone from an extra interview
// needs an open one first.
func (e *Engine) hire(t *tx, r refill, c conv) bool {
	if c.state == "extra" {
		var seat int
		if !t.get(&seat, `SELECT n FROM seats WHERE refill=? AND status='open' ORDER BY n LIMIT 1`, r.id) {
			return false
		}
		var slot string
		t.get(&slot, `SELECT interview FROM extras WHERE conv=?`, c.id)
		t.do(`DELETE FROM extras WHERE conv=?`, c.id)
		t.do(`UPDATE refills SET extra=MAX(extra-1,0) WHERE id=?`, r.id)
		t.do(`UPDATE seats SET conv=?,status='held',interview=? WHERE refill=? AND n=?`, c.id, slot, r.id, seat)
	}
	t.do(`UPDATE seats SET status='hired' WHERE conv=?`, c.id)
	e.set(t, c, "hired", "starts "+day(r.start_), 0)
	t.say(r, c, "hired")
	t.event("You hired %s.", c.name)
	return true
}

// Decide is the manager's choice after the interview.
func (e *Engine) Decide(conv int, hire bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tx("decide", func(t *tx) error {
		c, ok := t.conv(conv)
		r, _ := t.refill(`id=?`, c.refill)
		if !ok || c.state != "held" && c.state != "extra" || r.status != "running" {
			return ErrGone
		}
		if hire {
			if !e.hire(t, r, c) {
				return ErrFull
			}
			return nil
		}
		e.letGo(t, r, c)
		return nil
	})
}

// Hear takes what the manager said, by voice or typed. asked is the pay
// question on their screen, if any, so that a "yes" answers that one only.
func (e *Engine) Hear(ctx context.Context, text string, asked int) error {
	e.hearing.Lock() // one at a time, so answers come in order
	defer e.hearing.Unlock()
	var d lang.Desk
	e.mu.Lock()
	err := e.tx("heard", func(t *tx) error {
		t.do(`INSERT INTO manager(dir,text,at) VALUES('in',?,?)`, text, t.at)
		d = t.desk(asked)
		return nil
	})
	e.mu.Unlock()
	if err != nil {
		return err
	}
	// Reading may take a second or two, and holds nothing up.
	c := lang.ReadManager(ctx, e.model, d)
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tx("answer", func(t *tx) error {
		e.obey(t, c, asked)
		return nil
	})
}

func (e *Engine) obey(t *tx, c lang.Command, asked int) {
	r, ok := t.refill(active)
	running := ok && r.status == "running"
	var pending int
	switch c.Do {
	case "agree", "refuse":
		if !t.get(&pending, `SELECT id FROM approvals WHERE id=? AND status='pending'`, asked) {
			t.tell("That pay question is already settled.")
			return
		}
		e.settle(t, pending, c.Do == "agree", "you said no")
		if c.Do == "agree" {
			t.tell("Agreed. I've told them.")
		} else {
			t.tell("OK. I've offered them the usual pay.")
		}
	case "hire":
		var done, full []string
		for _, name := range c.Names {
			if p, ok := t.called(r, name, "'held','extra'"); running && ok {
				if e.hire(t, r, p) {
					done = append(done, name)
				} else {
					full = append(full, name)
				}
			}
		}
		if len(done) > 0 {
			t.tell("Done. I've told %s the good news.", and(done))
		}
		if len(full) > 0 {
			t.tell("There is no open place for %s. Turn someone down first, for example \"cancel %s\".", and(full), and(t.list(`SELECT c.name FROM seats s JOIN convs v ON v.id=s.conv JOIN candidates c ON c.id=v.person WHERE s.refill=? AND s.status='held' ORDER BY s.n LIMIT 1`, r.id)))
		} else if len(done) == 0 {
			t.tell("They don't have an interview any more, so nobody was hired.")
		}
	case "drop":
		var done []string
		for _, name := range c.Names {
			if p, ok := t.called(r, name, "'held','extra','backup'"); running && ok {
				e.letGo(t, r, p)
				done = append(done, name)
			}
		}
		if len(done) == 0 {
			t.tell("They aren't part of this request any more, so there was nothing to cancel.")
			return
		}
		var open int
		t.get(&open, `SELECT COUNT(*) FROM seats WHERE refill=? AND status='open'`, r.id)
		next := t.list(`SELECT c.name FROM convs v JOIN candidates c ON c.id=v.person WHERE v.refill=? AND v.state IN ('extra','backup') ORDER BY v.state='backup',v.since,v.id LIMIT ?`, r.id, open)
		then := ""
		if open > 0 && len(next) > 0 {
			then = " " + and(next) + map[bool]string{true: " is", false: " are"}[len(next) == 1] + " next in line."
		} else if open > 0 {
			then = " Nobody is waiting, so the place goes to the next person who says yes."
		}
		t.tell("Done. I've told %s it won't go ahead this time.%s", and(done), then)
	case "more":
		if !running {
			t.tell("Tell me who you need first: the job, how many people, and by when.")
			return
		}
		e.more(t, r, c)
	case "stop":
		if !ok {
			t.tell("%s", t.over())
			return
		}
		e.stop(t, r)
	case "request", "start":
		if running && (c.Pay > 0 || c.Shift != "") {
			t.tell("People have already been offered %s a month, %s, so that can't change now. To change it, say \"stop the request\" and then start a new one.", lang.Rupees(r.pay), r.shift)
			return
		}
		if running {
			t.tell("I'm still filling the last request. Press \"Stop this request\" first if you want a new one.")
			return
		}
		e.request(t, r, ok, c)
	default:
		if c.Message == "" {
			c.Message = t.brief(r, running)
		}
		t.tell("%s", c.Message)
	}
}

// request builds up what is needed, then shows the terms. Nobody is messaged
// until the manager has seen them and said yes.
func (e *Engine) request(t *tx, r refill, ok bool, c lang.Command) {
	if !ok {
		t.do(`INSERT INTO refills(status,role,area,shift,shift_kind,pay,openings,max_km,day,start,created) VALUES('asking','','','','',0,0,0,'','',?)`, t.at)
		r, _ = t.refill(active)
	}
	if c.Role != "" && c.Role != r.role {
		t.do(`UPDATE refills SET (role,area,shift,shift_kind,pay,max_km,details)=(SELECT role,area,shift,shift_kind,pay,max_km,details FROM jobs WHERE role=? ORDER BY id DESC LIMIT 1) WHERE id=?`, c.Role, r.id)
	}
	if c.Count > 0 {
		t.do(`UPDATE refills SET openings=? WHERE id=?`, c.Count, r.id)
	}
	if d, ok := lang.Date(c.Day, e.now()); ok {
		t.do(`UPDATE refills SET day=?,start=? WHERE id=?`, c.Day, d.Format("Mon 2 Jan 2006"), r.id)
	}
	if c.Pay >= 5000 && c.Pay <= 200000 {
		t.do(`UPDATE refills SET pay=? WHERE id=?`, c.Pay, r.id)
	}
	if c.Shift != "" {
		t.do(`UPDATE refills SET shift=?,shift_kind=? WHERE id=?`, c.Shift, lang.ShiftKind(c.Shift), r.id)
	}
	var shown int
	t.get(&shown, `SELECT asked FROM refills WHERE id=?`, r.id)
	was := r
	r, _ = t.refill(active)
	late := false
	if start, err := time.ParseInLocation("Mon 2 Jan 2006", r.start_, e.now().Location()); err == nil && !start.After(e.now()) {
		if d, ok := lang.Date(r.day, e.now()); ok { // the day went by while the terms were on the screen
			late = shown == 1
			t.do(`UPDATE refills SET start=? WHERE id=?`, d.Format("Mon 2 Jan 2006"), r.id)
			r, _ = t.refill(active)
		}
	}
	switch {
	case shown == 1 && c.Pay > 0 && (c.Pay < 5000 || c.Pay > 200000):
		t.tell("Tell me the full pay for a month, like \"make the pay 22000\". It is %s now.", lang.Rupees(r.pay))
	case r.role == "":
		t.tell("Which job is it: sales, delivery or warehouse?")
	case r.openings == 0:
		t.tell("How many people do you need?")
	case r.day == "":
		t.tell("Which day should they start?")
	case late:
		t.tell("The start day we had has passed, so it's now %s: %d × %s in %s, %s, %s a month. Shall I message your bench?", day(r.start_), r.openings, r.role, r.area, r.shift, lang.Rupees(r.pay))
	case c.Do == "start" && shown == 1:
		for i := 1; i <= r.openings; i++ {
			t.do(`INSERT INTO seats(refill,n) VALUES(?,?)`, r.id, i)
		}
		t.do(`UPDATE refills SET status='running',created=? WHERE id=?`, t.at, r.id)
		t.tell("On it. I'll ask you if anyone wants different terms.")
	case shown == 1 && r.role != "" && c.Role == "" && c.Count == 0 && c.Day == "" && c.Pay == 0 && c.Shift == "":
		t.tell("I didn't catch what to change. You can change the job, how many people, the day, the shift (\"shift 8 to 5\") or the pay (\"pay 22000\"). The store stays the same. Or say \"yes\" to start.")
	case shown == 1 && (r.role != was.role || r.openings != was.openings || r.start_ != was.start_ || r.pay != was.pay || r.shift != was.shift):
		t.tell("Changed. It's now %d × %s in %s, %s, %s a month, starting %s. Shall I message your bench?", r.openings, r.role, r.area, r.shift, lang.Rupees(r.pay), day(r.start_))
	default:
		var last string
		t.get(&last, `SELECT at FROM jobs WHERE role=? ORDER BY id DESC LIMIT 1`, r.role)
		t.do(`UPDATE refills SET asked=1 WHERE id=?`, r.id)
		t.tell("From your %s job: %d × %s in %s, %s, %s a month, starting %s. Shall I message your bench?", last, r.openings, r.role, r.area, r.shift, lang.Rupees(r.pay), day(r.start_))
	}
}

// Stop ends the request and tells everyone who was waiting.
func (e *Engine) Stop() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tx("stop", func(t *tx) error {
		r, ok := t.refill(active)
		if !ok {
			return ErrGone
		}
		e.stop(t, r)
		return nil
	})
}

func (e *Engine) stop(t *tx, r refill) {
	e.finish(t, r, "stopped")
	if r.status == "asking" {
		t.tell("OK, I've dropped it. Nobody was messaged.")
		return
	}
	t.tell("Stopped. I've told everyone who was waiting.")
}

// over is the answer to "stop" when nothing is going on.
func (t *tx) over() string {
	r, ok := t.refill(lastRun)
	switch {
	case ok && r.status == "filled":
		return fmt.Sprintf("That request is already finished, so there is nothing left to stop. You hired %s, starting %s. Tell me when you need someone else.", and(t.hired(r)), day(r.start_))
	case ok:
		return "That request is already stopped. Nobody is being messaged. Tell me when you need someone."
	}
	return "There is nothing to stop. Nobody has been messaged."
}

// WriteAsThem lets someone at the screen play a candidate. The words take the
// same road as any other reply.
func (e *Engine) WriteAsThem(conv int, text string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var person int
	if err := e.db.QueryRow(`SELECT v.person FROM convs v JOIN refills r ON r.id=v.refill WHERE v.id=? AND (r.status='running' OR (r.status='filled' AND v.state='hired'))`, conv).Scan(&person); err != nil {
		return ErrOver
	}
	return e.w.Write(conv, person, text, e.ms())
}

// WriteAsManager sends the manager's own words. Arya reads what comes back.
func (e *Engine) WriteAsManager(conv int, text string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tx("write", func(t *tx) error {
		c, ok := t.conv(conv)
		r, _ := t.refill(`id=?`, c.refill)
		if !ok || r.status != "running" && c.state != "hired" {
			return ErrOver
		}
		pay := c.pay
		if c.asking() {
			pay = r.pay
		}
		// The figure in a chat and the one in the database must not differ.
		if n := lang.Amount(text); n > 0 && n != pay {
			return ErrPay
		}
		if c.state == "for_you" || c.state == "silent" || c.state == "asked" {
			t.do(`UPDATE convs SET unclear=0 WHERE id=?`, c.id)
			e.set(t, c, "asked", "you wrote to them", 8*hour)
		}
		t.send(c, "manager", text, "you")
		return nil
	})
}

// CancelOne is a demo control: someone with a place changes their mind.
func (e *Engine) CancelOne() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var conv, person int
	if err := e.db.QueryRow(`SELECT v.id,v.person FROM convs v JOIN refills r ON r.id=v.refill WHERE v.state='held' AND r.status='running' ORDER BY v.since DESC LIMIT 1`).Scan(&conv, &person); err != nil {
		return ErrGone
	}
	return e.w.CancelNow(conv, person, e.ms())
}
