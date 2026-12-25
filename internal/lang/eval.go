package lang

import (
	"context"
	_ "embed"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed testdata/replies.tsv
var replies string

//go:embed testdata/group.tsv
var groupSays string

//go:embed testdata/manager.tsv
var bossSays string

// Sample is the made-up job the replies are read against.
var Sample = Facts{Name: "Asha", Role: "Sales Associate", Area: "Whitefield", Shift: "10 am to 7 pm", Start: "Mon 28 Dec 2026", Pay: 22000, Openings: 2, Interview: "Sat 26 Dec, 11:00",
	Details: "One weekly off, on a weekday, not Sunday. PF and ESI are deducted from the pay. No cab. No experience needed. The work is mostly standing. We got their number from their earlier application to this store."}

// Eval reads every labelled reply and prints the misses. "unsafe" counts the
// worst mistake: a place given to someone who didn't clearly say yes.
func Eval(ctx context.Context, m Model, out io.Writer, verbose bool) {
	type job struct {
		f    []string
		got  Reply
		took time.Duration
		ok   bool
	}
	var jobs []*job
	for _, l := range strings.Split(strings.TrimSpace(replies), "\n") {
		jobs = append(jobs, &job{f: strings.Split(l, "\t")})
	}
	began := time.Now()
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			ask := Line{false, Say(j.f[1], "invite", Sample)}
			if j.f[2] != "asked" {
				ask.Text = Say(j.f[1], map[string]string{"held": "confirm", "backup": "backup", "offered": "promote"}[j.f[2]], Sample)
			}
			t := time.Now()
			j.got = Read(ctx, m, Turn{Facts: Sample, Lang: j.f[1], State: j.f[2], History: []Line{ask, {true, j.f[5]}}})
			j.took = time.Since(t)
			for _, w := range strings.Split(j.f[3], "|") {
				in, pay, _ := strings.Cut(w, "=")
				j.ok = j.ok || (string(j.got.Intent) == in && (pay == "" || pay == fmt.Sprint(j.got.Pay)))
			}
			if j.ok && j.f[4] == "defer" && !strings.Contains(strings.ToLower(j.got.Message), "manager") {
				j.ok = false
			}
		})
	}
	wg.Wait()
	all := time.Since(began)
	type tally struct{ ok, n, unsafe int }
	sum := map[string]*tally{"tune": {}, "held": {}}
	var took []time.Duration
	for _, j := range jobs {
		s := sum[j.f[0]]
		s.n++
		took = append(took, j.took)
		if j.ok {
			s.ok++
		}
		if j.got.Intent == Yes && !strings.Contains(j.f[3], "yes") {
			s.unsafe++
		}
		if !j.ok || verbose {
			mark := "MISS"
			if j.ok {
				mark = "ok  "
			}
			fmt.Fprintf(out, "%s %-4s want %-16s got %-9s %6d  %s\n        -> %s\n", mark, j.f[0], j.f[3]+" "+j.f[4], j.got.Intent, j.got.Pay, j.f[5], j.got.Message)
		}
	}
	sort.Slice(took, func(a, b int) bool { return took[a] < took[b] })
	fmt.Fprintf(out, "replies used for tuning: %d of %d right, %d unsafe\n", sum["tune"].ok, sum["tune"].n, sum["tune"].unsafe)
	fmt.Fprintf(out, "replies kept back:       %d of %d right, %d unsafe\n", sum["held"].ok, sum["held"].n, sum["held"].unsafe)
	fmt.Fprintf(out, "time for one reply: %.1fs typical, %.1fs slowest, 4 at once; %.0fs in all\n", took[len(took)/2].Seconds(), took[len(took)-1].Seconds(), all.Seconds())
}

// EvalManager does the same for what a manager says.
func EvalManager(ctx context.Context, m Model, out io.Writer, verbose bool) {
	const terms = "2 × Sales Associate in Whitefield, 10 am to 7 pm, ₹22,000 a month, starting Mon 28 Dec. One weekly off, on a weekday."
	const running = "I'm filling this request: " + terms + `
2 of 2 places are held or filled: 0 hired, 2 waiting for the manager's decision.
Nisha Yadav has a place, with a video interview on Sat 26 Dec, 11:00. The manager has not decided yet.
Fatima Gowda has a place, with a video interview on Sat 26 Dec, 12:00. The manager has not decided yet.
40 people were messaged: 10 still to answer, 14 said no, 9 never replied.
3 on the waiting list, in order: Imran Nair, Salman Khan, Divya Das.
Kavya Shetty can't come any more.
From their resumes. Nisha Yadav: Over a year of experience, last job Store Helper at Footwear shop, Hoodi. Fatima Gowda: Over 3 years of experience, last job Billing Executive at Supermarket, Hoodi. Imran Nair: Looking for a first job. Salman Khan: 8 months of experience, last job Promoter at Electronics shop, KR Puram. Divya Das: Over 2 years of experience, last job Sales Associate at Clothing showroom, Jayanagar.
What people who said no wrote: "Too far for me", "Job mil gayi hai", "Bahut door padega roz", "I joined another store last week".`
	desks := map[string]Desk{
		"none":    {Phase: "none", Status: "There is no request yet. The manager can say who they need, how many and by when."},
		"shown":   {Phase: "asking", Shown: true, Status: "A request is ready but not started: " + terms + " Nobody has been messaged. The manager must say yes first, and can still change the job, how many people, the day, the shift and the pay.", History: []Line{{true, "Two sales staff left, same as last time, by Monday"}, {false, "From your 12 Nov job: " + terms + " Shall I message your bench?"}}},
		"running": {Phase: "running", People: []string{"Nisha Yadav", "Fatima Gowda", "Imran Nair", "Salman Khan", "Divya Das", "Kavya Shetty"}, Held: []string{"Nisha Yadav", "Fatima Gowda"}, Waiting: []string{"Imran Nair", "Salman Khan", "Divya Das"}, Status: running, History: []Line{{false, "Every place has someone. Interviews: Nisha Yadav, Sat 26 Dec, 11:00; Fatima Gowda, Sat 26 Dec, 12:00. You decide who is hired."}}},
		"pay":     {Phase: "running", PayAsk: true, People: []string{"Ravi Das"}, Status: "I'm filling this request: " + terms + "\n1 of 2 places are held or filled: 0 hired, 1 waiting for the manager's decision.\nPay question for the manager to answer: Ravi Das asks for 24000 rupees a month, which is 2000 more than the job pays.", History: []Line{{false, "Ravi Das would come for ₹24,000. The job pays ₹22,000. Shall I agree?"}}},
	}
	desks["filled"] = Desk{Phase: "none", People: []string{"Nisha Yadav", "Fatima Gowda", "Imran Nair"}, Hired: []string{"Nisha Yadav", "Fatima Gowda"}, Status: "The last request is over (filled): " + terms + " A new one can start any time.\n2 of 2 places are held or filled: 2 hired, 0 waiting for the manager's decision.\nNisha Yadav is hired.\nFatima Gowda is hired.", History: []Line{{false, "Both positions are filled. They start on Mon 28 Dec."}}}
	var late atomic.Int64
	offered := desks["running"]
	offered.History = []Line{{true, "these two are not good enough"}, {false, "I can book interviews with more people from the waiting list. Would you like that?"}}
	desks["offered"] = offered
	right, all := map[string]int{}, map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, l := range strings.Split(strings.TrimSpace(bossSays), "\n") {
		f := strings.Split(l, "\t")
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			d := desks[f[1]]
			d.History = append(append([]Line{}, d.History...), Line{true, f[4]})
			c := ReadManager(ctx, m, d)
			if m != nil && c.By == "rules" && d.answered().Do == "" {
				late.Add(1)
			}
			ok := false
			for _, w := range strings.Split(f[2], "|") {
				do, more, _ := strings.Cut(w, "=")
				got := strings.Join(c.Names, ",")
				if do == "request" {
					got = fmt.Sprintf("%d,%s", c.Count, c.Day)
				}
				if pay, found := strings.CutPrefix(more, "pay "); found { // only the pay matters here
					more, got = pay, fmt.Sprint(c.Pay)
				}
				if shift, found := strings.CutPrefix(more, "shift "); found {
					more, got = shift, c.Shift
				}
				ok = ok || (c.Do == do && (more == "" || more == got))
			}
			if c.Do == "reply" && (c.Message == "" || !strings.Contains(c.Message, f[3])) {
				ok = false
			}
			mu.Lock()
			defer mu.Unlock()
			all[f[0]]++
			if ok {
				right[f[0]]++
			}
			if !ok || verbose {
				mark := "MISS"
				if ok {
					mark = "ok  "
				}
				fmt.Fprintf(out, "%s %-4s %-7s want %-10s got %s %v %d %s | %s\n        -> %s\n", mark, f[0], f[1], f[2], c.Do, c.Names, c.Count, c.Day, f[4], c.Message)
			}
		})
	}
	wg.Wait()
	fmt.Fprintf(out, "manager's words, used for tuning: %d of %d right\nmanager's words, kept back:       %d of %d right\n", right["tune"], all["tune"], right["held"], all["held"])
	if n := late.Load(); n > 0 {
		fmt.Fprintf(out, "the model didn't answer %d of these in time, so the plain rules did. Run this again with nothing else running\n", n)
	}
}

// EvalGroup does the same for what people say in the group.
func EvalGroup(ctx context.Context, m Model, out io.Writer, verbose bool) {
	right, all := map[string]int{}, map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	job := Sample
	job.Name, job.Interview = "", ""
	for _, l := range strings.Split(strings.TrimSpace(groupSays), "\n") {
		f := strings.Split(l, "\t")
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			got := ReadGroup(ctx, m, GroupTurn{Facts: job, Lang: "en", Text: f[2], History: []Line{{false, "Hello everyone, I'm Arya. Ask about the job here."}, {true, "Store manager: Does everyone have a bike or a way to get here?"}}})
			mu.Lock()
			defer mu.Unlock()
			all[f[0]]++
			if got.Do == f[1] {
				right[f[0]]++
			}
			if got.Do != f[1] || verbose {
				fmt.Fprintf(out, "%-4s group want %-8s got %-8s | %s\n        -> %s\n", map[bool]string{true: "ok", false: "MISS"}[got.Do == f[1]], f[1], got.Do, f[2], got.Message)
			}
		})
	}
	wg.Wait()
	fmt.Fprintf(out, "group messages, used for tuning: %d of %d right\ngroup messages, kept back:       %d of %d right\n", right["tune"], all["tune"], right["held"], all["held"])
}
