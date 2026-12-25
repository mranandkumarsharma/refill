package engine

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"

	"refill/internal/world"
)

var ErrRoom = errors.New("this room is closed, because the interview isn't on any more")

// newRoom makes the video room for an interview, in the same transaction that
// holds the place. The key in the link is the candidate's only way in.
func (t *tx) newRoom(conv int) {
	t.do(`INSERT INTO rooms(conv,key) VALUES(?,?) ON CONFLICT(conv) DO UPDATE SET key=excluded.key`, conv, rand.Text())
}

// room is the candidate's link, or empty.
func (t *tx) room(conv int) string {
	var key string
	if !t.get(&key, `SELECT key FROM rooms WHERE conv=?`, conv) {
		return ""
	}
	return t.base + "/room?k=" + key
}

// resumes files one for everybody, and makes rooms for interviews that were
// booked before there were any.
func (e *Engine) resumes(t *tx, now time.Time) {
	var n int
	if t.get(&n, `SELECT COUNT(*) FROM resumes`); n == 0 {
		for _, p := range world.People(e.w.Seed()) {
			data, _ := json.Marshal(world.ResumeOf(p, e.w.Seed(), now))
			t.do(`INSERT INTO resumes VALUES(?,?)`, p.ID, string(data))
		}
	}
	var conv int
	for t.get(&conv, `SELECT id FROM convs WHERE state IN ('held','hired','extra') AND id NOT IN (SELECT conv FROM rooms) LIMIT 1`) {
		t.newRoom(conv)
	}
}

// Room is what one side of an interview may see. The manager asks by chat and
// gets the resume. The candidate asks by key and gets only the job.
func (e *Engine) Room(conv int, key string) (Row, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	where, arg := `o.conv=?`, any(conv)
	if key != "" {
		where, arg = `o.key=?`, key
	}
	rows, err := e.rows(`SELECT o.conv,o.key,v.state,v.pay,c.name,c.area lives,c.km,c.last_pay,COALESCE(s.interview,x.interview,'') interview,f.status request,f.role,f.area,f.shift,f.start,f.details,p.data resume
FROM rooms o JOIN convs v ON v.id=o.conv JOIN candidates c ON c.id=v.person JOIN refills f ON f.id=v.refill JOIN resumes p ON p.person=c.id LEFT JOIN seats s ON s.conv=v.id LEFT JOIN extras x ON x.conv=v.id WHERE `+where, arg)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrRoom
	}
	r := rows[0]
	out := Row{"conv": r["conv"]}
	for _, k := range []string{"state", "pay", "name", "interview", "role", "area", "shift", "start", "details"} {
		out[k] = r[k]
	}
	if key == "" {
		out["resume"] = json.RawMessage(r["resume"].(string))
		out["link"] = e.Base + "/room?k=" + r["key"].(string)
		out["undecided"] = (r["state"] == "held" || r["state"] == "extra") && r["request"] == "running"
		for _, k := range []string{"lives", "km", "last_pay"} {
			out[k] = r[k]
		}
	}
	return out, nil
}
