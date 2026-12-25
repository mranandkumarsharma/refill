// Package sim runs Refill on a virtual clock with a scripted manager. The
// crash tests and the comparison both use it.
package sim

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"refill/internal/engine"
	"refill/internal/lang"
	"refill/internal/world"
)

// MaxPay is the most the scripted manager agrees to, in both methods.
const MaxPay = 24000

func init() { world.Sync = "OFF" }

type Run struct {
	Dir    string
	Seed   uint64
	Clock  time.Time
	Fail   func(string)
	Always func(*engine.Engine) error // checked after every step
	Model  lang.Model                 // nil for the rules alone

	world *world.World
}

type Result struct {
	Status       string
	Held, Hired  int
	Minutes      float64 // until every place first had someone; -1 if never
	Asked, Msgs  int
	Resent       int
	ManagerTurns int
	Approvals    int
	Cancelled    int
}

func (r *Run) open() (*world.World, *engine.Engine, error) {
	w, err := world.Open(filepath.Join(r.Dir, "world.db"), r.Seed, 1)
	if err != nil {
		return nil, nil, err
	}
	e, err := engine.Open(filepath.Join(r.Dir, "refill.db"), w, r.Model, 1, func() time.Time { return r.Clock })
	if err != nil {
		w.Close()
		return nil, nil, err
	}
	e.Fail, r.world = r.Fail, w
	return w, e, nil
}

func num(v any) int { n, _ := v.(int64); return int(n) }

// Go opens the databases and works until the request ends or nothing is left
// to do. After a crash, calling it again carries on.
func (r *Run) Go(ctx context.Context) (res Result, err error) {
	w, e, err := r.open()
	if err != nil {
		return res, err
	}
	defer w.Close()
	defer e.Close()
	res.Minutes = -1
	for range 20000 {
		did, err := e.Step(ctx)
		if err != nil {
			return res, err
		}
		if r.Always != nil {
			if err := r.Always(e); err != nil {
				return res, err
			}
		}
		if did {
			continue
		}
		v, err := e.View()
		if err != nil {
			return res, err
		}
		acted, done, err := r.manager(ctx, e, v)
		if err != nil {
			return res, err
		}
		if acted {
			continue
		}
		next := e.NextDue()
		if n := w.NextDue(); n > 0 && (next == 0 || n < next) {
			next = n
		}
		if done || next == 0 {
			f := v["refill"].([]engine.Row)[0]
			res.Status = f["status"].(string)
			if f["held_at"] != nil {
				res.Minutes = float64(num(f["held_at"])-num(f["created"])) / float64(world.Minute)
			}
			for _, s := range v["seats"].([]engine.Row) {
				switch s["status"] {
				case "hired":
					res.Hired++
					res.Held++
				case "held":
					res.Held++
				}
			}
			m := v["meta"].([]engine.Row)[0]
			res.Msgs, res.Resent = num(m["sent"]), v["resent"].(int)
			for _, p := range v["people"].([]engine.Row) {
				if p["conv"] != nil {
					res.Asked++
				}
				if p["state"] == "cancelled" {
					res.Cancelled++
				}
			}
			for _, m := range v["manager"].([]engine.Row) {
				if m["dir"] == "in" {
					res.ManagerTurns++
				} else if strings.HasSuffix(m["text"].(string), "Shall I agree?") {
					res.Approvals++
				}
			}
			return res, nil
		}
		if t := time.UnixMilli(next); t.After(r.Clock) {
			r.Clock = t
		}
	}
	return res, fmt.Errorf("did not finish")
}

// manager speaks, agrees to reasonable pay, and hires once all are held.
func (r *Run) manager(ctx context.Context, e *engine.Engine, v engine.Row) (acted, done bool, err error) {
	fs := v["refill"].([]engine.Row)
	if len(fs) == 0 {
		return true, false, e.Hear(ctx, "Two sales staff left. I need replacements by Monday, same as last time.", 0)
	}
	switch fs[0]["status"] {
	case "asking":
		return true, false, e.Hear(ctx, "yes", 0)
	case "running":
	default:
		return false, true, nil
	}
	for _, a := range v["approvals"].([]engine.Row) {
		pay := num(a["pay"])
		return true, false, e.Approve(num(a["id"]), pay, pay <= MaxPay)
	}
	held := 0
	seats := v["seats"].([]engine.Row)
	for _, s := range seats {
		if s["status"] == "held" || s["status"] == "hired" {
			held++
		}
	}
	// Half a day after booking, the interviews are over.
	if held == len(seats) {
		over := time.UnixMilli(int64(num(fs[0]["held_at"])) + 12*60*world.Minute)
		if n := r.world.NextDue(); r.Clock.Before(over) {
			if n == 0 || n > over.UnixMilli() {
				r.Clock = over
				return true, false, nil
			}
			return false, false, nil
		}
		for _, s := range seats {
			if s["status"] == "held" {
				return true, false, e.Decide(num(s["conv"]), true)
			}
		}
	}
	return false, false, nil
}
