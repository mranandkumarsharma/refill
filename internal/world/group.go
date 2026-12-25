package world

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
)

// Member is one person in a group chat.
type Member struct{ Conv, Person int }

// What people say in a group. Questions come from asks.
var chatter = [2][]string{
	{"Okay, thank you", "Noted, thanks", "Is anyone else coming from Marathahalli?", "Sounds good"},
	{"Theek hai, dhanyavaad", "Ok ji, samajh gaya", "Koi aur KR Puram se aa raha hai kya?", "Achha, badhiya"},
}

// Post delivers one group message to everybody, once. A few of them write back.
func (w *World) Post(key, kind string, to []Member, now int64) error {
	tx, err := w.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT OR IGNORE INTO posted(key,at) VALUES(?,?)`, key, now)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	many := map[string]int{"open": 3, "manager": 2}[kind]
	if n == 0 { // a repeat, stopped here
		many = 0
	}
	h := fnv.New64a()
	fmt.Fprint(h, w.seed, key)
	r := rand.New(rand.NewPCG(h.Sum64(), 2))
	first := r.IntN(len(asks[0])) // so that no two ask the same
	for _, i := range r.Perm(len(to)) {
		p := w.people[to[i].Person]
		if many == 0 {
			break
		}
		if p.Silent || !p.Interested || p.Trick || p.Human {
			continue
		}
		l := 0
		if p.Lang == "hi" {
			l = 1
		}
		text := asks[l][(first+2*many)%len(asks[l])]
		if kind == "manager" && many == 1 {
			text = chatter[l][r.IntN(len(chatter[l]))]
		}
		wait := int64(5 + 9*(3-many) + r.IntN(5))
		if _, err := tx.Exec(`INSERT OR IGNORE INTO heard(id,conv,person,text,due) VALUES(?,?,?,?,?)`, fmt.Sprintf("%s-by-%d", key, p.ID), to[i].Conv, p.ID, text, now+wait*Minute/w.scale); err != nil {
			return err
		}
		many--
	}
	return tx.Commit()
}

// Say lets someone at the screen write in the group as this person.
func (w *World) Say(conv, person int, text string, now int64) error {
	_, err := w.db.Exec(`INSERT INTO heard(id,conv,person,text,due) SELECT 'typed-g'||(COUNT(*)+1),?,?,?,? FROM heard WHERE id LIKE 'typed-%'`, conv, person, text, now)
	return err
}

// Heard returns what was said in the group and not read yet. Someone typing at
// the screen goes first.
func (w *World) Heard(now int64, limit int) ([]Reply, error) {
	rows, err := w.db.Query(`SELECT id,conv,person,text,due FROM heard WHERE acked=0 AND due<=? ORDER BY id NOT LIKE 'typed-%',due,n LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Reply
	for rows.Next() {
		var r Reply
		if err := rows.Scan(&r.ID, &r.Conv, &r.Person, &r.Text, &r.Due); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (w *World) AckHeard(id string) error {
	_, err := w.db.Exec(`UPDATE heard SET acked=1 WHERE id=?`, id)
	return err
}
