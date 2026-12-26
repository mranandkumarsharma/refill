// Package lang is the agent's side of the conversation. A language model reads
// each reply, picks one action and writes the answer; plain rules check it and
// stand in when it is down. Nothing here scores or ranks a person.
package lang

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Intent string

const (
	Yes      Intent = "yes"
	No       Intent = "no"
	AskPay   Intent = "ask_pay"
	Question Intent = "question"
	Cancel   Intent = "cancel"
	Unclear  Intent = "unclear"
	Later    Intent = "later"     // wants time to think
	HandOver Intent = "hand_over" // wants a person, or is upset
)

type Reply struct {
	Intent Intent   `json:"intent"`
	Pay    int      `json:"pay"`
	Topics []string `json:"-"` // what they asked, when the rules read it
	// Message is the model's own answer or question, once checked.
	Message string `json:"message"`
	By      string `json:"-"` // "rules" or the model's name
}

// Note is what a manager's voice note asks for. Zero values were not said.
type Note struct {
	Role  string `json:"role"`
	Count int    `json:"count"`
	Day   string `json:"day"` // an English weekday, "tomorrow", or empty
	Pay   int    `json:"pay"`
	Same  bool   `json:"same"`
	Shift string `json:"-"` // like "8 am to 5 pm". Only the rules fill it
}

var (
	comma  = regexp.MustCompile(`(\d),(\d)`)
	amount = regexp.MustCompile(`\b(\d{4,6})\b|\b(\d{1,3})\s*(?:k\b|hazaar|hazar|hajaar|hajar|thousand|हज़ार|हजार)`)
	punct  = regexp.MustCompile(`[^\p{L}\p{M}\p{N}']+`)
	// With one of these, a "yes" or "ok" isn't a yes to the job yet.
	hesitant = regexp.MustCompile(`\b(let me|think|thinking|tell you|get back to you|later|maybe|perhaps|not sure|ask (?:my|at)|soch|sochke|sochna|pooch|puch|poochh|batata|batati|bataunga|bataungi|shayad)\b|सोच|पूछ|बताऊ|शायद`)
	keepIt   = regexp.MustCompile(`\b(don't|dont|do not|not|never|mat|nahi) (?:\w+ )?cancel\b|\bcancel (?:mat|na|nahi)\b`)
	flatNo   = regexp.MustCompile(`^ (?:(?:no|nahi|nahin|नहीं|not interested|already working|already got|job|mil gayi|hai|sorry|sir|madam|ma'am|ji|bhai|thanks|thank you|please|abhi|any more|anymore) )+$`)
)

func clean(s string) string {
	s = strings.ToLower(s)
	s = comma.ReplaceAllString(s, "$1$2")
	return " " + strings.TrimSpace(punct.ReplaceAllString(s, " ")) + " "
}

func has(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, " "+w+" ") {
			return true
		}
	}
	return false
}

// Amount finds a monthly pay figure, or 0.
func Amount(s string) int {
	m := amount.FindStringSubmatch(clean(s))
	if m == nil {
		return 0
	}
	if m[1] != "" {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	n, _ := strconv.Atoi(m[2])
	return n * 1000
}

// signals says whether a reply has any word for yes, and any for no.
func signals(s string) (yes, no bool) {
	for _, polite := range []string{" no problem ", " koi baat nahi ", " koi problem nahi ", " koi dikkat nahi ", " ha ha "} {
		s = strings.ReplaceAll(s, polite, " ")
	}
	no = has(s, "no", "not interested", "nahi", "nahin", "already working", "already got", "mil gayi", "नहीं")
	yes = has(s, "yes", "haan", "ha", "han", "ok", "okay", "sure", "interested", "theek hai", "thik hai", "aa jaunga", "aa jaungi", "i will come", "हाँ", "हां")
	if has(s, "not interested") {
		yes = false
	}
	return
}

// mostPay is the highest monthly pay a figure is taken for.
const mostPay = 200000

// ReplyByRules reads plain replies. Mixed signals are Unclear, never a guess.
func ReplyByRules(text string, offered int) Reply {
	s := clean(text)
	r := Reply{Intent: Unclear, By: "rules"}
	asks := strings.Contains(text, "?")
	if has(s, "cancel") && !asks && !keepIt.MatchString(s) || has(s, "can't come", "cannot come", "can't make it", "nahi aa paunga", "nahi aa paungi", "nahi aa sakta", "nahi aa sakti", "nahi aa sakte", "nahi ho payega") {
		r.Intent = Cancel
		return r
	}
	if n := Amount(text); n > offered && n <= mostPay { // more than that is a PIN code or a phone number
		r.Intent, r.Pay = AskPay, n
		return r
	}
	for topic, words := range map[string][]string{
		"pay":      {"salary", "pay", "kitna", "paisa", "in hand"},
		"shift":    {"shift", "timing", "timings", "time", "kab"},
		"location": {"where", "kahan", "location", "address"},
		"ai":       {"robot", "bot", "computer", "real person"},
	} {
		if asks && has(s, words...) {
			r.Topics = append(r.Topics, topic)
		}
	}
	if len(r.Topics) > 0 {
		r.Intent = Question
		return r
	}
	yes, no := signals(s)
	switch {
	case asks || yes == no: // a question we don't know, both, or neither
	case yes && hesitant.MatchString(s):
		r.Intent = Later
	case yes:
		r.Intent = Yes
	case no:
		r.Intent = No
	}
	return r
}

var roles = []struct {
	role  string
	words []string
}{
	{"Sales Associate", []string{"sales", "salesman", "salesmen", "सेल्स"}},
	{"Delivery Executive", []string{"delivery", "rider", "riders", "डिलीवरी"}},
	{"Warehouse Associate", []string{"warehouse", "godown", "packer", "packers", "वेयरहाउस", "गोदाम"}},
}

var numbers = map[string]int{
	"a": 1, "one": 1, "ek": 1, "एक": 1, "two": 2, "दो": 2, "three": 3, "teen": 3, "तीन": 3,
	"four": 4, "chaar": 4, "char": 4, "चार": 4, "five": 5, "paanch": 5, "panch": 5, "पांच": 5, "पाँच": 5,
}

var days = map[string][]string{
	"Monday": {"monday", "somvaar", "somwar", "somvar", "सोमवार"}, "Tuesday": {"tuesday", "mangalvaar", "mangalwar", "मंगलवार"},
	"Wednesday": {"wednesday", "budhvaar", "budhwar", "बुधवार"}, "Thursday": {"thursday", "guruvaar", "guruwar", "गुरुवार"},
	"Friday": {"friday", "shukravaar", "shukrawar", "शुक्रवार"}, "Saturday": {"saturday", "shanivaar", "shaniwar", "शनिवार"},
	"Sunday": {"sunday", "ravivaar", "raviwar", "itvaar", "रविवार"}, "tomorrow": {"tomorrow"},
}

var (
	people   = []string{"person", "people", "guy", "guys", "boy", "boys", "staff", "log", "logon", "bande", "banda", "ladke", "ladka", "candidate", "candidates", "replacement", "replacements", "associate", "associates", "executive", "executives", "लोग"}
	payWords = []string{"salary", "pay", "paid", "tankhwah", "tankha", "rupees", "rs", "paise", "paisa", "वेतन", "सैलरी", "तनख्वाह"}
)

func NoteByRules(text string) Note {
	s := clean(text)
	var n Note
	for _, r := range roles {
		if n.Role == "" && has(s, r.words...) {
			n.Role = r.role
		}
	}
	for d, w := range days {
		if has(s, w...) {
			n.Day = d
		}
	}
	who, about := n.Role != "" || has(s, people...), has(s, payWords...)
	// The numbers in "20 thousand" and "8 to 5" aren't people.
	rest := s
	if n.Shift = Hours(text); n.Shift != "" {
		rest = clean(hours.ReplaceAllString(strings.ToLower(text), " "))
	}
	n.Pay = wantedPay(rest)
	words := strings.Fields(amount.ReplaceAllString(rest, " "))
	for i, w := range words {
		if v, err := strconv.Atoi(w); err == nil && about && !who && n.Pay == 0 && v >= 8 && v < 100 {
			n.Pay = v * 1000 // "pay 20 only"
		}
		if (about || aboutTime(s) || n.Pay > 0 || w == "a") && !who {
			continue // "a salary of 20000", "give me a minute"
		}
		if v, err := strconv.Atoi(w); err == nil && v > 0 && v <= 20 && n.Count == 0 {
			n.Count = v
		}
		if v := numbers[w]; v > 0 && n.Count == 0 {
			n.Count = v
		}
		// "do" is Hindi for two, but also an English verb.
		if w == "do" && n.Count == 0 && i+1 < len(words) && has(" "+words[i+1]+" ", "log", "logon", "sales", "delivery", "warehouse", "staff", "bande", "ladke") {
			n.Count = 2
		}
	}
	n.Same = has(s, "same", "last time", "pichli baar", "waise hi", "wahi", "पिछली बार", "वही", "वैसे ही")
	return n
}

// Date is the next such day after now, if it is a day we know.
func Date(day string, now time.Time) (time.Time, bool) {
	for i := 1; i <= 7; i++ {
		d := now.AddDate(0, 0, i)
		if day == "tomorrow" || d.Weekday().String() == day {
			return d, true
		}
	}
	return time.Time{}, false
}

func IsYes(text string) bool {
	return ReplyByRules(text, 1<<30).Intent == Yes || has(clean(text), "same")
}
