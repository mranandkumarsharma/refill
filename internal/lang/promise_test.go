package lang

import (
	"context"
	"regexp"
	"strings"
	"testing"
)

var told = regexp.MustCompile(`[Ss]ay "([^"]+)"| or "([^"]+)"`)

// Whatever Arya tells the manager to say has to work when they say it, in
// every phase and whatever the model makes of it. She once asked for "stop the
// request" again and again, after the request was over.
func TestWhatSheAsksForWorks(t *testing.T) {
	people := []string{"Nisha Yadav", "Nisha Nair", "Imran Nair"}
	desks := map[string]Desk{
		"none":    {Phase: "none"},
		"filled":  {Phase: "none", Hired: people, People: people},
		"asking":  {Phase: "asking"},
		"shown":   {Phase: "asking", Shown: true},
		"running": {Phase: "running", Held: people[:2], Waiting: people[2:], People: people},
		"pay":     {Phase: "running", PayAsk: true, Held: people[:2], Waiting: people[2:], People: people},
	}
	for phase, d := range desks {
		for _, do := range []string{"request", "start", "agree", "refuse", "hire", "more", "drop", "stop", "reply"} {
			m := fake{c: Command{Do: do}}
			for _, said := range []string{"close this", "close this out", "stop it", "stop the request", "cancel", "cancel Nisha", "Nisha?", "not Imran", "hire Nisha", "hmm"} {
				d.History = []Line{{true, said}}
				first := ReadManager(context.Background(), m, d)
				if first.Do != "reply" {
					continue
				}
				if phase != "running" && phase != "pay" && (strings.Contains(first.Message, "turn down") || strings.Contains(first.Message, "their card") || first.Message == askStop) {
					t.Errorf("%s, model says %s, %q: nothing is running, but she said %q", phase, do, said, first.Message)
				}
				for _, w := range told.FindAllStringSubmatch(first.Message, -1) {
					d.History = []Line{{true, said}, {false, first.Message}, {true, w[1] + w[2]}}
					if then := ReadManager(context.Background(), m, d); then.Do == "reply" {
						t.Errorf("%s, model says %s, %q: she asked for %q, and then said %q", phase, do, said, w[1]+w[2], then.Message)
					}
				}
			}
		}
	}
}

func TestYesToHerQuestion(t *testing.T) {
	d := Desk{Phase: "running", Held: []string{"Nisha Yadav", "Imran Nair"}}
	const turnDown = "Do you want me to turn down Imran Nair? If so, say \"cancel Imran Nair\"."
	for _, c := range []struct{ asked, said, want string }{
		{askStop, "yes", "stop"}, {askStop, "yes please", "stop"}, {askStop, "haan", "stop"}, {askStop, "no", "reply"}, {askStop, "ok but why?", "reply"},
		{turnDown, "yes", "drop"}, {turnDown, "no don't", "reply"}, {"Every place has someone.", "yes", "reply"},
	} {
		d.History = []Line{{false, c.asked}, {true, c.said}}
		if got := ReadManager(context.Background(), fake{c: Command{Do: "reply", Message: "OK."}}, d); got.Do != c.want {
			t.Errorf("%q, %q: %s, want %s", c.asked, c.said, got.Do, c.want)
		}
	}
	ready := Desk{Phase: "asking", Shown: true}
	for _, c := range []struct{ asked, said, model, want string }{
		{"It's now 1 × Sales Associate. Shall I message your bench?", "yes", "stop", "start"},
		{"Nobody has been messaged yet. Say \"yes\" to start, or \"cancel the request\" to drop it.", "yes", "stop", "start"},
		{"It's now 1 × Sales Associate. Shall I message your bench?", "yes but at 20000", "start", "request"},
		{"There is only the Whitefield store.", "yes", "stop", "reply"}, // a yes to what? She asks again
		{"It's now 1 × Sales Associate. Shall I message your bench?", "no, leave it", "stop", "stop"},
	} {
		ready.History = []Line{{false, c.asked}, {true, c.said}}
		if got := ReadManager(context.Background(), fake{c: Command{Do: c.model}}, ready); got.Do != c.want {
			t.Errorf("%q, %q, model says %s: %s, want %s", c.asked, c.said, c.model, got.Do, c.want)
		}
	}
	d.PayAsk = true // two questions are open, so a yes isn't clear enough
	d.History = []Line{{false, askStop}, {true, "yes"}}
	if got := ReadManager(context.Background(), fake{c: Command{Do: "agree"}}, d); got.Do != "reply" {
		t.Errorf("with a pay question open: %s", got.Do)
	}
}

func TestAPlainAnswerOnPay(t *testing.T) {
	d := Desk{Phase: "running", PayAsk: true}
	const ask = "Ravi Das would come for ₹24,000. The job pays ₹22,000. Shall I agree?"
	for _, c := range []struct{ asked, said, model, want string }{
		{ask, "yes", "reply", "agree"}, {ask, "yes that's fine", "refuse", "agree"}, {ask, "haan", "reply", "agree"},
		{ask, "no", "reply", "refuse"}, {ask, "nahi", "agree", "refuse"},
		{ask, "ok but why so much", "agree", "reply"}, {ask, "yes, but only 23000", "agree", "reply"}, {ask, "who is he?", "reply", "reply"},
		{"Every place has someone.", "yes", "reply", "reply"},
	} {
		d.History = []Line{{false, c.asked}, {true, c.said}}
		if got := ReadManager(context.Background(), fake{c: Command{Do: c.model}}, d); got.Do != c.want {
			t.Errorf("%q, model says %s: %s, want %s", c.said, c.model, got.Do, c.want)
		}
	}
}
