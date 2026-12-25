package lang

import (
	"testing"
	"time"
)

func TestReplies(t *testing.T) {
	for text, want := range map[string]Intent{
		"Yes, I'm interested": Yes, "Haan ji": Yes, "haan, koi problem nahi": Yes, "Theek hai": Yes,
		"Not interested": No, "Nahi, abhi nahi": No, "Job mil gayi hai": No,
		"₹24,000 milega toh aaunga": AskPay, "I can come for 24k": AskPay, "24 hazaar chahiye": AskPay,
		"Salary kitna hai?": Question, "Yes, but where is the store?": Question,
		"Sorry, main nahi aa paunga": Cancel, "Sorry, I can't come": Cancel,
		"Count me in": Unclear, "yes no maybe": Unclear, "": Unclear, "Can my brother come?": Unclear,
		"22000 is fine, yes": Yes,
	} {
		if got := ReplyByRules(text, 22000); got.Intent != want {
			t.Errorf("%q: got %s, want %s", text, got.Intent, want)
		}
	}
	if Amount("₹1,24,000") != 124000 || Amount("24k") != 24000 || Amount("call me") != 0 {
		t.Error("amounts")
	}
	if Rupees(124000) != "₹1,24,000" || Rupees(22000) != "₹22,000" || Rupees(900) != "₹900" {
		t.Error("rupees")
	}
}

func TestNotes(t *testing.T) {
	want := Note{Role: "Sales Associate", Count: 2, Day: "Monday", Same: true}
	for _, s := range []string{
		"Two sales staff left. I need replacements by Monday, same as last time.",
		"Do sales wale chale gaye, somvaar tak chahiye, pichli baar jaisa",
		"दो सेल्स वाले चले गए, सोमवार तक चाहिए, पिछली बार जैसा",
	} {
		if got := NoteByRules(s); got != want {
			t.Errorf("%q: %+v", s, got)
		}
	}
	if n := NoteByRules("What do you do?"); n.Count != 0 {
		t.Error("the English word do is not a number")
	}
}

func TestDateKnowsOnlyRealDays(t *testing.T) {
	now := time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC) // a Friday
	for day, want := range map[string]string{"tomorrow": "26 Dec", "Monday": "28 Dec", "Friday": "1 Jan", "Mon 28 Dec": "", "someday": "", "": ""} {
		d, ok := Date(day, now)
		if ok != (want != "") || ok && d.Format("2 Jan") != want {
			t.Errorf("%q: %v %v", day, d, ok)
		}
	}
}
