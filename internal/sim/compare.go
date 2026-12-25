package sim

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"

	"refill/internal/engine"
	"refill/internal/world"
)

// Compare runs both methods on the same invented people, in the same order,
// with the same pay limit, and prints what happened.
func Compare(ctx context.Context, out io.Writer, runs int) error {
	const openings, pay = 2, 22000
	root, err := os.MkdirTemp("", "refill-compare-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	type row struct {
		r                    Result
		minutes, calls, held int
		err                  error
	}
	rows := make([]row, runs)
	sem := make(chan struct{}, max(1, runtime.NumCPU()/2))
	var wg sync.WaitGroup
	for i := range rows {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			seed := uint64(1000 + i)
			dir := filepath.Join(root, fmt.Sprint(i))
			if rows[i].err = os.Mkdir(dir, 0o700); rows[i].err != nil {
				return
			}
			run := &Run{Dir: dir, Seed: seed, Clock: time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)}
			if rows[i].r, rows[i].err = run.Go(ctx); rows[i].err != nil {
				return
			}
			order, err := bench(dir, seed)
			if err != nil {
				rows[i].err = err
				return
			}
			rows[i].minutes, rows[i].calls, rows[i].held = world.CallDownTheList(order, openings, pay, MaxPay)
			os.RemoveAll(dir)
		})
	}
	wg.Wait()
	var a, b, turns, calls []float64
	fullA, fullB := 0, 0
	for _, r := range rows {
		if r.err != nil {
			return r.err
		}
		if r.r.Minutes >= 0 {
			fullA++
			a = append(a, r.r.Minutes)
		}
		if r.held == openings {
			fullB++
			b = append(b, float64(r.minutes))
		}
		turns = append(turns, float64(r.r.ManagerTurns+r.r.Approvals+r.r.Hired))
		calls = append(calls, float64(r.calls))
	}
	fmt.Fprintf(out, "%d simulated requests for %d people, the same invented bench for both\n\n", runs, openings)
	fmt.Fprintf(out, "%-42s %12s %18s\n", "", "Refill", "calling in order")
	fmt.Fprintf(out, "%-42s %12d %18d\n", "requests with both places held", fullA, fullB)
	fmt.Fprintf(out, "%-42s %12.0f %18.0f\n", "minutes until both are held, typical", at(a, .5), at(b, .5))
	fmt.Fprintf(out, "%-42s %12.0f %18.0f\n", "the same, slowest one in ten", at(a, .9), at(b, .9))
	fmt.Fprintf(out, "%-42s %12s %18.0f\n", "minutes a person spends on calls, typical", "0", at(b, .5))
	fmt.Fprintf(out, "%-42s %12.0f %18s\n", "things the manager says or taps, typical", at(turns, .5), "-")
	fmt.Fprintf(out, "%-42s %12s %18.0f\n", "calls made, typical", "0", at(calls, .5))
	fmt.Fprint(out, "\nThe people, their reply times and the length of a call (4 minutes, or 1 if\nnobody answers) are all assumptions. This is not evidence about real hiring.\n")
	return nil
}

func bench(dir string, seed uint64) ([]world.Person, error) {
	w, err := world.Open(filepath.Join(dir, "world.db"), seed, 1)
	if err != nil {
		return nil, err
	}
	defer w.Close()
	e, err := engine.Open(filepath.Join(dir, "refill.db"), w, nil, 1, time.Now)
	if err != nil {
		return nil, err
	}
	defer e.Close()
	ids, _, err := e.Offer("Sales Associate")
	if err != nil {
		return nil, err
	}
	people := world.People(seed)
	var out []world.Person
	for _, id := range ids {
		out = append(out, people[id-1])
	}
	return out, nil
}

func at(v []float64, q float64) float64 {
	if len(v) == 0 {
		return 0
	}
	sort.Float64s(v)
	return v[int(q*float64(len(v)-1))]
}
