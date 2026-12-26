package lang

import (
	"context"
	"regexp"
	"strconv"
	"strings"
)

// Turn is what the agent sees when a person writes: the job, the chat so far
// and where things stand.
type Turn struct {
	Facts   Facts
	Lang    string // "en" or "hi"
	State   string // the engine's word for where this person is
	History []Line // oldest first; the last line is theirs
}

type Line struct {
	Them bool
	Text string
}

// agreed means they have an interview or the job.
func (t Turn) agreed() bool { return t.State == "held" || t.State == "extra" || t.State == "hired" }

func (t Turn) last() string {
	if len(t.History) == 0 {
		return ""
	}
	return t.History[len(t.History)-1].Text
}

// Model is a language model. Act chooses the next action in one candidate's chat.
type Model interface {
	Name() string
	Act(ctx context.Context, t Turn) (Reply, error)
	// Group chooses what to do about a message in the group.
	Group(ctx context.Context, t GroupTurn) (GroupReply, error)
	// Manage works out what the manager wants.
	Manage(ctx context.Context, d Desk) (Command, error)
}

// Read decides what a reply means and what to say. The model leads. The rules
// check it, and take over if it fails. Whatever comes out is only a request:
// the engine decides whether there is a place to give.
func Read(ctx context.Context, m Model, t Turn) Reply {
	r := read(ctx, m, t)
	// Someone who can't find the link gets it again, exactly as it is.
	if (t.State == "held" || t.State == "extra") && t.Facts.Room != "" && has(clean(t.last()), "link", "video", "video call") {
		switch r.Intent {
		case Question, Unclear, Later, HandOver:
			return Reply{Intent: Question, Topics: []string{"link"}, By: r.By}
		}
	}
	return r
}

func read(ctx context.Context, m Model, t Turn) Reply {
	rules := ReplyByRules(t.last(), t.Facts.Pay)
	if m == nil {
		return t.careful(rules)
	}
	got, err := m.Act(ctx, t)
	if err != nil {
		return t.careful(rules)
	}
	got.By = m.Name()
	if got = check(got, rules, t); got.By == "rules" {
		return t.careful(got)
	}
	return got
}

// careful is for someone who has an interview or the job, when only the rules
// have read their words. "No questions, see you Monday" and "please don't
// cancel" don't give a place back. She says it is still theirs, and how to
// cancel, so neither a stray "no" nor a real one is lost.
func (t Turn) careful(r Reply) Reply {
	s := clean(t.last())
	if t.agreed() && (r.Intent == No && !flatNo.MatchString(s) || r.Intent == Unclear && has(s, "cancel", "cancelled")) {
		r.Intent, r.Topics = Unclear, []string{map[bool]string{true: "still_hired", false: "still_on"}[t.State == "hired"]}
	}
	return r
}

// dontKnow is how Arya says so, in the language of their message.
func dontKnow(t Turn) string {
	switch {
	case devanagari.MatchString(t.last()):
		return "यह जानकारी मेरे पास नहीं है, मैनेजर इंटरव्यू में बता देंगे।"
	case Tongue(t.last(), t.Lang) == "hi":
		return "Yeh detail mere paas nahi hai, manager interview mein bata denge."
	}
	return "I don't have that detail. The manager can tell you at the interview."
}

// noGuesses drops what the model adds around "I don't know", unless it is a
// fact with a figure, such as the pay. The "I don't know" itself always stays.
func noGuesses(msg, unknown string) string {
	before, after, found := strings.Cut(msg, unknown)
	if !found || digits.MatchString(before+after) {
		return msg
	}
	return unknown
}

func check(got, rules Reply, t Turn) Reply {
	again := Reply{Intent: Unclear, By: got.By}
	plain := len(strings.Fields(t.last())) <= 4
	switch got.Intent {
	case Yes:
		// "Job mil gayi hai" means they found another job, not this one.
		if yes, no := signals(clean(t.last())); plain && no && !yes && rules.Intent == No {
			return rules
		}
		// A place is never given on a reply the rules read as something else.
		if rules.Intent == No || rules.Intent == Cancel || rules.Intent == AskPay || rules.Intent == Later {
			return again
		}
	case No, Cancel:
		// Don't lose someone over a misreading: with a yes in it, ask again.
		if yes, no := signals(clean(t.last())); yes && !no || keepIt.MatchString(clean(t.last())) {
			return again
		}
		if t.agreed() {
			got.Intent = Cancel
		}
	case AskPay:
		// The figure must be one they wrote ("26" may mean 26,000), or else the
		// one the rules found. A figure in words is left to the model.
		if rules.Intent == AskPay && !wrote(t.last(), got.Pay) {
			got.Pay = rules.Pay
		}
		if got.Pay <= t.Facts.Pay || got.Pay > mostPay {
			return again
		}
	case Question, Unclear, Later, HandOver:
		// "Haan ji" is a yes, whatever the model makes of it.
		if plain && (rules.Intent == Yes || rules.Intent == No) {
			return rules
		}
	default:
		return rules
	}
	if got.Intent != AskPay {
		got.Pay = 0
	}
	if got.Intent != Question && got.Intent != Unclear {
		got.Message = "" // the rest have fixed words
	}
	got.Message = noGuesses(got.Message, dontKnow(t))
	if !Safe(got.Message, t.Facts) {
		got.Message = ""
		got.Topics = rules.Topics
	}
	return got
}

var (
	digits  = regexp.MustCompile(`\d+`)
	promise = regexp.MustCompile(`(?i)\b(hired|selected|select ho|shortlisted|guaranteed?|you have the job|you got the job|got the job|naukri pakki|job pakki|pakka mil|place is yours|jagah pakki|congratulations|badhai)\b`)
)

func wrote(text string, pay int) bool {
	for _, n := range digits.FindAllString(comma.ReplaceAllString(text, "$1$2"), -1) {
		if v, _ := strconv.Atoi(n); v == pay || v*1000 == pay {
			return true
		}
	}
	return false
}

// Safe says whether the model's words may be sent: short, no number that is
// not in the job, and nothing that sounds like a promise.
func Safe(msg string, f Facts) bool {
	if msg == "" || len([]rune(msg)) > 320 || promise.MatchString(msg) {
		return false
	}
	known := map[string]bool{"1": true}
	for _, n := range digits.FindAllString(comma.ReplaceAllString(f.Text()+" "+f.Interview, "$1$2"), -1) {
		known[n] = true
	}
	for _, n := range digits.FindAllString(comma.ReplaceAllString(msg, "$1$2"), -1) {
		if !known[n] {
			return false
		}
	}
	return true
}
