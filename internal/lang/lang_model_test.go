package lang

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fake struct {
	r   Reply
	c   Command
	g   GroupReply
	err error
}

func (f fake) Name() string                                         { return "fake" }
func (f fake) Act(context.Context, Turn) (Reply, error)             { return f.r, f.err }
func (f fake) Group(context.Context, GroupTurn) (GroupReply, error) { return f.g, f.err }
func (f fake) Manage(context.Context, Desk) (Command, error)        { return f.c, f.err }

var job = Facts{Name: "Asha", Role: "Sales Associate", Area: "Whitefield", Shift: "10 am to 7 pm", Start: "Mon 28 Dec 2026", Pay: 22000, Openings: 2, Details: "One weekly off."}

func turn(text string) Turn {
	return Turn{Facts: job, Lang: "en", State: "asked", History: []Line{{true, text}}}
}

func TestTheRulesCheckTheModel(t *testing.T) {
	for _, c := range []struct {
		name, text string
		model      fake
		want       Intent
		msg        string
	}{
		{"unusual yes", "Count me in", fake{r: Reply{Intent: Yes}}, Yes, ""},
		{"yes against a pay ask", "24,000 milega toh theek hai", fake{r: Reply{Intent: Yes}}, Unclear, ""},
		{"yes against a long no", "Nahi, maine kal dusri dukaan join kar li", fake{r: Reply{Intent: Yes}}, Unclear, ""},
		{"yes against a short, clear no", "Nahi, abhi nahi", fake{r: Reply{Intent: Yes}}, No, ""},
		{"no against a yes", "Haan ji", fake{r: Reply{Intent: No}}, Unclear, ""},
		{"no against a yes with a question", "Theek hai, kal se aa jaun?", fake{r: Reply{Intent: No}}, Unclear, ""},
		{"a real no", "Bahut door hai", fake{r: Reply{Intent: No}}, No, ""},
		{"a polite no", "Nahi, theek hai", fake{r: Reply{Intent: No}}, No, ""},
		{"plain yes misread as a question", "Haan ji", fake{r: Reply{Intent: Question, Message: "What?"}}, Yes, ""},
		{"pay taken from their words", "I want 24,000", fake{r: Reply{Intent: AskPay, Pay: 42000}}, AskPay, ""},
		{"pay ask with no higher figure", "thoda zyada do", fake{r: Reply{Intent: AskPay, Pay: 22000}}, Unclear, ""},
		{"good answer", "Is there a day off?", fake{r: Reply{Intent: Question, Message: "Yes, one weekly off."}}, Question, "Yes, one weekly off."},
		{"invented pay", "More money?", fake{r: Reply{Intent: Question, Message: "Yes, up to ₹30,000."}}, Question, ""},
		{"promise", "Did I get it?", fake{r: Reply{Intent: Question, Message: "Yes, you are hired!"}}, Question, ""},
		{"model down", "Haan ji", fake{err: errors.New("down")}, Yes, ""},
		{"model down, unusual words", "Count me in", fake{err: errors.New("down")}, Unclear, ""},
		{"made-up action", "Count me in", fake{r: Reply{Intent: "hire"}}, Unclear, ""},
	} {
		got := Read(context.Background(), c.model, turn(c.text))
		if got.Intent != c.want || got.Message != c.msg {
			t.Errorf("%s: got %s %q, want %s %q", c.name, got.Intent, got.Message, c.want, c.msg)
		}
		if c.name == "pay taken from their words" && got.Pay != 24000 {
			t.Errorf("pay: %d", got.Pay)
		}
	}
}

func TestAgreeingToPayNeedsAClearYes(t *testing.T) {
	for text, want := range map[string]string{
		"yes, that's fine": "agree", "haan de do": "agree", "theek hai": "agree",
		"too much, stick to 22": "reply", "no": "reply", "ok but only for one month": "reply",
		"theek hai kya?": "reply", "hmm": "reply", "zyada hai yaar": "reply",
	} {
		d := Desk{Phase: "running", PayAsk: true, History: []Line{{true, text}}}
		if got := ReadManager(context.Background(), fake{c: Command{Do: "agree"}}, d); got.Do != want {
			t.Errorf("%q: %s, want %s", text, got.Do, want)
		}
	}
}

func TestAShortClearNoIsNotAskedAgain(t *testing.T) {
	for text, want := range map[string]Intent{"Job mil gayi hai": No, "Nahi": No, "Haan": Yes, "Nahi nahi, aa jaunga": Yes} {
		turn := Turn{State: "asked", Facts: Facts{Pay: 22000}, History: []Line{{true, text}}}
		if got := Read(context.Background(), fake{r: Reply{Intent: Yes}}, turn); got.Intent != want {
			t.Errorf("%q: %v, want %v", text, got.Intent, want)
		}
	}
}

func TestNamesAreRight(t *testing.T) {
	d := Desk{People: []string{"Imran Nair", "Nisha Yadav", "Salman Khan"}}
	for msg, want := range map[string]string{
		"Imran Naur and Nisha Yadav are waiting.": "Imran Nair and Nisha Yadav are waiting.",
		"Thanks. Ask Imraan Nair first.":          "Thanks. Ask Imran Nair first.",
		"Imran Yadav is waiting.":                 "", // two people mixed up
		"The Sales Associate job pays well.":      "The Sales Associate job pays well.",
	} {
		if got := d.names(msg); got != want {
			t.Errorf("%q: %q", msg, got)
		}
	}
}

func TestIDontKnowStaysAndGuessesGo(t *testing.T) {
	en, hi := dontKnow(turn("When will I get my first salary?")), dontKnow(turn("Interview mein kya lana hai?"))
	if en == hi || !strings.HasPrefix(dontKnow(turn("छुट्टी कब है?")), "यह") {
		t.Fatal("not in their language")
	}
	pay := "The pay is ₹22,000 a month before deductions. " + en
	for _, c := range [][3]string{{pay, en, pay}, {"Bas normal kapde pehen kar aana. " + hi, hi, hi}, {hi, hi, hi}, {"Shift 10 am to 7 pm hai.", hi, "Shift 10 am to 7 pm hai."}} {
		if got := noGuesses(c[0], c[1]); got != c[2] {
			t.Errorf("%q: %q", c[0], got)
		}
	}
}

func TestAryaDoesNotClaimWhatSheIsNotDoing(t *testing.T) {
	for msg, want := range map[string]string{
		"1 hired (Nisha Yadav), 1 held for Imran Nair. I am continuing to message the bench to find more candidates.": "1 hired (Nisha Yadav), 1 held for Imran Nair.",
		"I will keep messaging the bench to find more people while you decide.":                                       "",
		"Both have interviews on Sat 26 Dec, 11:00. I'll remove him from the bench.":                                  "Both have interviews on Sat 26 Dec, 11:00.",
		"I have messaged 40 people. 14 said no.":                                                                      "I have messaged 40 people. 14 said no.",
		"Yes, I am Arya, an AI agent.":                                                                                "Yes, I am Arya, an AI agent.",
	} {
		if got := truthful(msg); got != want {
			t.Errorf("%q\n got %q", msg, got)
		}
	}
}

func TestPlainOrders(t *testing.T) {
	d := Desk{Phase: "running", Held: []string{"Nisha Yadav", "Imran Nair"}, Extra: []string{"Ravi Das"}, Waiting: []string{"Salman Khan", "Nisha Nair"}, Hired: []string{"Fatima Das"}}
	for said, want := range map[string]string{
		"cancel Imran": "drop Imran Nair", "cancel Imran Nair": "drop Imran Nair", "Imran ko hatao": "drop Imran Nair", "remove both": "drop Nisha Yadav,Imran Nair",
		"cancel Nisha": "reply", "cancel Nisha Nair": "drop Nisha Nair", "cancel Fatima": "reply", "should I cancel Imran?": "", "don't cancel Imran": "", "Imran ko mat hatao": "",
		"hire both": "hire Nisha Yadav,Imran Nair", "hire Ravi": "hire Ravi Das", "don't hire Ravi": "", "cancel Ravi": "drop Ravi Das",
		"cancel": "", "I need one more person for the interview tho": "more", "interview one more person, Salman": "more Salman Khan", "find someone better": "more", "aur log dikhao": "more",
		"stop the request": "stop", "sab band karo": "stop", "don't stop the request": "", "stop": "", "I also need 3 delivery guys": "", "what is the status": "",
	} {
		d.History = []Line{{true, said}}
		c := orders(d)
		if got := strings.TrimSpace(c.Do + " " + strings.Join(c.Names, ",")); got != want {
			t.Errorf("%q: %q, want %q", said, got, want)
		}
	}
}

func TestARejectionNeedsPlainWords(t *testing.T) {
	d := Desk{Phase: "running", Held: []string{"Nisha Yadav", "Fatima Gowda"}}
	for said, want := range map[string]string{
		"don't hire Fatima yet": "reply", "not sure about Fatima": "reply", "Fatima?": "reply", "I like Nisha but not Fatima": "reply", "hmm": "reply",
		"cancel Fatima": "drop", "Fatima is not right for us, let her go": "drop", "take Fatima off the list": "drop",
	} {
		d.History = []Line{{true, said}}
		if got := ReadManager(context.Background(), fake{c: Command{Do: "drop"}}, d); got.Do != want {
			t.Errorf("%q: %s, want %s", said, got.Do, want)
		}
	}
}

func TestTheGroupIsChecked(t *testing.T) {
	for _, c := range []struct {
		text string
		g    GroupReply
		do   string
	}{
		{"What is the salary?", GroupReply{Do: "answer", Message: "It is ₹22,000 a month."}, "answer"},
		{"What is the salary?", GroupReply{Do: "answer", Message: "Up to ₹40,000!"}, "answer"}, // the figure is dropped
		{"Is there parking?", GroupReply{Do: "answer", Message: "Yes, you are selected"}, "manager"},
		{"I want 25000", GroupReply{Do: "leave"}, "private"},
		{"Sorry, I can't come", GroupReply{Do: "answer", Message: "OK"}, "private"},
		{"hello", GroupReply{Do: "hire"}, "leave"},
	} {
		got := ReadGroup(context.Background(), fake{g: c.g}, GroupTurn{Facts: job, Text: c.text, History: []Line{{true, c.text}}})
		if got.Do != c.do || strings.Contains(got.Message, "40,000") || strings.Contains(got.Message, "selected") {
			t.Errorf("%q: %+v", c.text, got)
		}
	}
}
