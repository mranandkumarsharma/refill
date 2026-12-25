package sim

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"refill/internal/engine"
)

var start = time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)

type crash struct{ at string }

// attempt runs until the end or until the run crashes.
func attempt(r *Run) (res Result, crashed bool, err error) {
	defer func() {
		if p := recover(); p != nil {
			if _, ok := p.(crash); !ok {
				panic(p)
			}
			crashed = true
		}
	}()
	res, err = r.Go(context.Background())
	return
}

func check(e *engine.Engine) error { return e.Check() }

func outcome(r Result) string {
	return fmt.Sprintf("%s held=%d hired=%d asked=%d msgs=%d approvals=%d cancelled=%d", r.Status, r.Held, r.Hired, r.Asked, r.Msgs, r.Approvals, r.Cancelled)
}

// seed is a run with pay questions and a cancellation in it.
const seed = 35

func TestCrashAtEveryStep(t *testing.T) {
	points := 0
	base := &Run{Dir: t.TempDir(), Seed: seed, Clock: start, Fail: func(string) { points++ }, Always: check}
	want, _, err := attempt(base)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("no crash: %s; %d places to crash", outcome(want), points)
	if want.Status != "filled" || want.Approvals == 0 || want.Cancelled == 0 || points < 100 {
		t.Fatal("the scenario should fill the job and be long enough to matter")
	}
	for k := 1; k <= points; k++ {
		t.Run(fmt.Sprint(k), func(t *testing.T) {
			t.Parallel()
			n, where := 0, ""
			r := &Run{Dir: t.TempDir(), Seed: seed, Clock: start}
			r.Fail = func(p string) {
				if n++; n == k {
					where = p
					panic(crash{p})
				}
			}
			_, crashed, err := attempt(r)
			if !crashed {
				t.Fatalf("no crash at %d: %v", k, err)
			}
			r.Fail, r.Always = nil, check
			got, _, err := attempt(r)
			if err != nil {
				t.Fatalf("after a crash %s: %v", where, err)
			}
			if outcome(got) != outcome(want) {
				t.Fatalf("after a crash %s:\n got %s\nwant %s", where, outcome(got), outcome(want))
			}
		})
	}
}

func TestManyCrashesInOneRun(t *testing.T) {
	for seed := uint64(1); seed <= 60; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewPCG(seed, 1))
			r := &Run{Dir: t.TempDir(), Seed: seed, Clock: start, Always: check}
			r.Fail = func(p string) {
				if rnd.IntN(25) == 0 {
					panic(crash{p})
				}
			}
			crashes := 0
			for {
				res, crashed, err := attempt(r)
				if err != nil {
					t.Fatal(err)
				}
				if !crashed {
					if res.Status != "filled" || res.Hired != 2 {
						t.Fatalf("ended as %q", res.Status)
					}
					t.Logf("%d crashes, %s, %d repeats stopped", crashes, outcome(res), res.Resent)
					return
				}
				if crashes++; crashes > 2000 {
					t.Fatal("no progress")
				}
			}
		})
	}
}
