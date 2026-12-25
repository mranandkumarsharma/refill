package sim

import (
	"context"
	"fmt"
	"testing"
	"time"

	"refill/internal/engine"
)

// A place that opens goes to the waiting list, not to whoever writes at that
// moment. Someone cancels in every run, just before another reply arrives.
func TestNobodyJumpsTheQueue(t *testing.T) {
	for seed := uint64(1); seed <= 60; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			before, waiting, cancelled := map[int]string{}, 0, false
			r := &Run{Dir: t.TempDir(), Seed: seed, Clock: start}
			r.Always = func(e *engine.Engine) error {
				v, err := e.View()
				if err != nil {
					return err
				}
				now, w := map[int]string{}, 0
				for _, p := range v["people"].([]engine.Row) {
					id, s := num(p["id"]), p["state"].(string)
					if now[id] = s; s == "backup" {
						w++
					}
					if s == "held" && before[id] == "asked" && waiting > 0 {
						return fmt.Errorf("%s got a place ahead of %d people waiting", p["name"], waiting)
					}
				}
				before, waiting = now, w
				// Cancel now, then jump to when the next reply is due, so that
				// both are waiting to be read together.
				if next := r.world.NextDue(); w > 0 && !cancelled && next > r.Clock.UnixMilli() {
					if cancelled = e.CancelOne() == nil; cancelled {
						r.Clock = time.UnixMilli(next)
					}
				}
				return e.Check()
			}
			if _, err := r.Go(context.Background()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
