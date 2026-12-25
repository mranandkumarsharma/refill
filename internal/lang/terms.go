package lang

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	unwantedBefore = regexp.MustCompile(`\b(not|instead of|than|from|by|mat)\s*$`)
	unwantedAfter  = regexp.MustCompile(`^\s*(rupees |a month |mahina )?(((is|was|are|hai) )?((too|very|bahut|so) )?(low|less|high|much|kam|zyada|jyada|nahi|nahin)|more|extra|aur)\b`)
	hours          = regexp.MustCompile(`\b(\d{1,2})(?:[:.](\d\d))?\s*(am|pm|a\.m\.|p\.m\.)?\s*(?:baje\s*)?(?:to|till|until|se|-|–)\s*(\d{1,2})(?:[:.](\d\d))?\s*(am|pm|a\.m\.|p\.m\.)?(?:\s|\W|$)`)
)

// wantedPay is the pay the manager wants. "20 thousand is too low, make it
// 21500" has two figures, and "5000 more" isn't a month's pay.
func wantedPay(s string) (pay int) {
	for _, at := range amount.FindAllStringIndex(s, -1) {
		if !unwantedBefore.MatchString(s[:at[0]]) && !unwantedAfter.MatchString(s[at[1]:]) {
			pay = Amount(s[at[0]:at[1]])
		}
	}
	return
}

func aboutTime(s string) bool {
	return has(s, "shift", "shifts", "timing", "timings", "time", "hours", "baje", "शिफ्ट", "बजे")
}

// Hours finds working hours, like "10 am to 7 pm", or returns "". Without am
// or pm it takes the usual reading: 8 to 5 is a day's work.
func Hours(text string) string {
	text = strings.ToLower(text)
	m := hours.FindStringSubmatch(text)
	if m == nil || m[3] == "" && m[6] == "" && !aboutTime(clean(text)) {
		return "" // "2 to 3 people"
	}
	at := func(h, min, half string) (int, bool) {
		n, _ := strconv.Atoi(h)
		mins, _ := strconv.Atoi(min)
		if n > 23 || mins > 59 || half != "" && (n == 0 || n > 12) {
			return 0, false
		}
		if half != "" {
			n %= 12
			if half[0] == 'p' {
				n += 12
			}
		}
		return n*60 + mins, true
	}
	from, ok1 := at(m[1], m[2], m[3])
	to, ok2 := at(m[4], m[5], m[6])
	if !ok1 || !ok2 {
		return ""
	}
	const noon, whole = 12 * 60, 24 * 60
	if m[3] == "" && from < 5*60 { // nobody starts at 2 at night without saying so
		from += noon
	}
	long := func() int { return (to - from + whole) % whole }
	if m[6] == "" && to <= noon && (long() < 4*60 || long() > 12*60) {
		to = (to + noon) % whole
	}
	if long() < 2*60 || long() > 14*60 {
		return ""
	}
	return clock(from) + " to " + clock(to)
}

func clock(t int) string {
	h, half := t/60, "am"
	if h >= 12 {
		h, half = h-12, "pm"
	}
	if h == 0 {
		h = 12
	}
	if t%60 > 0 {
		return fmt.Sprintf("%d:%02d %s", h, t%60, half)
	}
	return fmt.Sprintf("%d %s", h, half)
}

// ShiftKind is "night" for a shift that starts in the evening or at night. The
// bench is searched for people who can work then.
func ShiftKind(shift string) string {
	m := hours.FindStringSubmatch(shift)
	if m == nil {
		return "day"
	}
	h, _ := strconv.Atoi(m[1])
	if h %= 12; m[3] == "pm" {
		h += 12
	}
	if h >= 18 || h < 5 {
		return "night"
	}
	return "day"
}
