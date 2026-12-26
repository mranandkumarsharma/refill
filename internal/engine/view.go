package engine

import (
	"fmt"
)

type Row map[string]any

func (e *Engine) rows(q string, a ...any) ([]Row, error) {
	r, err := e.db.Query(q, a...)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	cols, _ := r.Columns()
	out := []Row{}
	for r.Next() {
		v := make([]any, len(cols))
		p := make([]any, len(cols))
		for i := range v {
			p[i] = &v[i]
		}
		if err := r.Scan(p...); err != nil {
			return nil, err
		}
		m := Row{}
		for i, c := range cols {
			m[c] = v[i]
		}
		out = append(out, m)
	}
	return out, r.Err()
}

// View is everything the screen shows.
func (e *Engine) View() (Row, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	// The one being worked on, or else the newest. An older one runs again when
	// someone hired for it can't start.
	const latest = `(SELECT COALESCE((SELECT id FROM refills WHERE ` + active + `),MAX(id)) FROM refills)`
	out := Row{"model": "rules only"}
	if e.model != nil {
		out["model"] = e.model.Name() + ", checked by rules"
	}
	for k, q := range map[string]string{
		"refill":    `SELECT * FROM refills WHERE id=` + latest,
		"people":    `SELECT c.id,c.name,c.role,c.area,c.km,v.id conv,COALESCE(v.state,'') state,COALESCE(v.why,'') why FROM candidates c LEFT JOIN convs v ON v.person=c.id AND v.refill=` + latest + ` ORDER BY c.id`,
		"seats":     `SELECT s.n,s.status,s.interview,s.conv,c.name,v.pay,(SELECT data->>'headline' FROM resumes WHERE person=c.id) headline FROM seats s LEFT JOIN convs v ON v.id=s.conv LEFT JOIN candidates c ON c.id=v.person WHERE s.refill=` + latest + ` ORDER BY s.n`,
		"extras":    `SELECT x.conv,x.interview,c.name,v.pay,(SELECT data->>'headline' FROM resumes WHERE person=c.id) headline FROM extras x JOIN convs v ON v.id=x.conv JOIN candidates c ON c.id=v.person WHERE x.refill=` + latest + ` ORDER BY v.since,v.id`,
		"group":     `SELECT p.id,p.conv,p.who,p.kind,p.text,p.by,COALESCE(c.name,'') name,COALESCE(q.conv,0) to_conv,COALESCE(d.name,'') to_name FROM posts p LEFT JOIN convs v ON v.id=p.conv LEFT JOIN candidates c ON c.id=v.person LEFT JOIN posts q ON q.id=p.reply_to LEFT JOIN convs w ON w.id=q.conv LEFT JOIN candidates d ON d.id=w.person WHERE p.refill=` + latest + ` ORDER BY p.id DESC LIMIT 60`,
		"approvals": `SELECT a.id,a.pay,c.name,v.id conv,(SELECT text FROM messages WHERE conv=v.id AND dir='in' ORDER BY id DESC LIMIT 1) words FROM approvals a JOIN convs v ON v.id=a.conv JOIN candidates c ON c.id=v.person WHERE a.status='pending' ORDER BY a.id`,
		"manager":   `SELECT id,dir,text FROM manager ORDER BY id DESC LIMIT 30`,
		"jobs":      `SELECT role,shift,pay,at FROM jobs ORDER BY id`,
		"events":    `SELECT id,at,text FROM events ORDER BY id DESC LIMIT 40`,
		"inbox":     `SELECT v.id conv,c.name,v.state,m.id,m.dir,m.kind,m.text FROM convs v JOIN candidates c ON c.id=v.person JOIN messages m ON m.id=(SELECT MAX(id) FROM messages WHERE conv=v.id AND sent=1) WHERE v.refill=` + latest + ` ORDER BY v.state='for_you' DESC,m.id DESC`,
		"meta":      `SELECT (SELECT v FROM meta WHERE k='starts') starts,(SELECT COUNT(*) FROM messages WHERE dir='out' AND sent=1) sent,(SELECT COUNT(*) FROM messages WHERE dir='in') got,(SELECT COUNT(*) FROM messages WHERE dir='in' AND by<>'rules') by_model,(SELECT COUNT(*) FROM convs WHERE refill=` + latest + `) chats`,
	} {
		r, err := e.rows(q)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		out[k] = r
	}
	unread, err := e.w.Inbox(e.ms(), 50)
	if err != nil {
		return nil, err
	}
	waiting := []Row{}
	for _, m := range unread {
		waiting = append(waiting, Row{"id": m.ID, "conv": m.Conv, "text": m.Text})
	}
	out["unread"] = waiting
	heard, err := e.w.Heard(e.ms(), 5)
	if err != nil {
		return nil, err
	}
	group := []Row{}
	for _, m := range heard {
		group = append(group, Row{"conv": m.Conv, "text": m.Text})
	}
	out["group_unread"] = group
	_, twice, resent, err := e.w.Audit()
	out["twice"], out["resent"] = twice, resent
	return out, err
}

func (e *Engine) Thread(conv int) ([]Row, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rows(`SELECT id,dir,kind,text,by,key FROM messages WHERE conv=? ORDER BY id`, conv)
}

// Check looks for broken promises. Tests run it after every crash.
func (e *Engine) Check() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for name, q := range map[string]string{
		"a held place without its person":        `SELECT COUNT(*) FROM seats s LEFT JOIN convs v ON v.id=s.conv WHERE s.status IN ('held','hired') AND (v.state IS NULL OR v.state<>s.status)`,
		"a person promised a place without it":   `SELECT COUNT(*) FROM convs v WHERE v.state IN ('held','hired') AND NOT EXISTS(SELECT 1 FROM seats s WHERE s.conv=v.id)`,
		"a place without a room":                 `SELECT COUNT(*) FROM convs v WHERE v.state IN ('held','hired','extra') AND NOT EXISTS(SELECT 1 FROM rooms o WHERE o.conv=v.id)`,
		"a room open to someone without a place": `SELECT COUNT(*) FROM rooms o JOIN convs v ON v.id=o.conv WHERE v.state NOT IN ('held','hired','extra')`,
		"an extra interview out of step":         `SELECT (SELECT COUNT(*) FROM extras x JOIN convs v ON v.id=x.conv WHERE v.state<>'extra')+(SELECT COUNT(*) FROM convs WHERE state='extra' AND id NOT IN (SELECT conv FROM extras))`,
		"two interviews at one time":             `SELECT COUNT(*) FROM extras x JOIN seats s ON s.refill=x.refill AND s.interview=x.interview`,
		"pay above the job without a yes":        `SELECT COUNT(*) FROM convs v JOIN refills r ON r.id=v.refill WHERE v.state IN ('held','hired') AND v.pay>r.pay AND NOT EXISTS(SELECT 1 FROM approvals a WHERE a.conv=v.id AND a.pay=v.pay AND a.status='yes')`,
	} {
		var n int
		if err := e.db.QueryRow(q).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%s: %d", name, n)
		}
	}
	var places int
	e.db.QueryRow(`SELECT COALESCE(SUM(openings),0) FROM refills WHERE status IN ('running','filled')`).Scan(&places)
	live, twice, _, err := e.w.Audit()
	if err != nil {
		return err
	}
	if live > places || twice > 0 {
		return fmt.Errorf("outside view: %d promises for %d places, %d people invited twice", live, places, twice)
	}
	return nil
}

// Offer lists who the rules would message, in order. For the comparison.
func (e *Engine) Offer(role string) (ids []int, pay int, err error) {
	rows, err := e.rows(`SELECT c.id,j.pay FROM candidates c JOIN jobs j ON j.role=c.role WHERE j.role=? AND c.shift IN ('any',j.shift_kind) AND c.km<=j.max_km AND c.last_pay<=j.pay ORDER BY c.km,c.id`, role)
	for _, r := range rows {
		ids = append(ids, int(r["id"].(int64)))
		pay = int(r["pay"].(int64))
	}
	return
}

// NextDue is when something next times out, or 0.
func (e *Engine) NextDue() (n int64) {
	e.db.QueryRow(`SELECT COALESCE(MIN(d),0) FROM (SELECT due d FROM convs WHERE due>0 UNION ALL SELECT due FROM approvals WHERE status='pending')`).Scan(&n)
	return
}
