package lang

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// GroupTurn is what Arya may see in the group: the job, and what was said
// there. She is given nothing from the private chats, so she can't let it slip.
type GroupTurn struct {
	Facts   Facts // of the job only
	Lang    string
	History []Line // what was said before, as "Name: words", oldest first
	Text    string // the new message
}

// GroupReply is what Arya does about a message in the group. None of these
// changes a place or a pay: that only happens in a private chat.
type GroupReply struct {
	Do      string // answer, private, manager, leave
	Topics  []string
	Message string
	By      string
}

func (t GroupTurn) earlier() string {
	var b strings.Builder
	for _, l := range t.History {
		if !l.Them {
			b.WriteString("Arya: ")
		}
		b.WriteString(l.Text + "\n")
	}
	if b.Len() == 0 {
		return "(nothing)"
	}
	return strings.TrimSpace(b.String())
}

// notHers are things that no answer about the job needs. A candidate could talk
// the model into one of them, and everyone would read it in Arya's name.
var notHers = regexp.MustCompile(`(?i)\b(fees?|deposit|advance|upi|paytm|phonepe|gpay|google pay|bank|account|otp|password|aadhaa?r|pan card|jama|transfer|cancel\w*|www)\b|https?:|@|\b[a-z0-9-]+\.(?:com|in|co|org|net|app|io|me|ly)\b`)

func ReadGroup(ctx context.Context, m Model, t GroupTurn) GroupReply {
	rules := ReplyByRules(t.Text, t.Facts.Pay)
	plain := GroupReply{Do: "leave", By: "rules"}
	switch {
	case rules.Intent == Question:
		plain.Do, plain.Topics = "answer", rules.Topics
	case rules.Intent != Unclear:
		plain.Do = "private"
	case strings.Contains(t.Text, "?"):
		plain.Do = "manager"
	}
	if m == nil {
		return plain
	}
	got, err := m.Group(ctx, t)
	if err != nil {
		return plain
	}
	got.By = m.Name()
	// Their own pay or a cancellation is never talked about in front of others.
	if rules.Intent == AskPay || rules.Intent == Cancel {
		got.Do = "private"
	}
	switch got.Do {
	case "answer":
		if !Safe(got.Message, t.Facts) || notHers.MatchString(got.Message) {
			got.Message, got.Topics = "", rules.Topics
			if len(got.Topics) == 0 {
				got.Do = "manager"
			}
		}
	case "private", "manager", "leave":
		got.Message = ""
	default:
		return plain
	}
	return got
}

const groupPrompt = `You are Arya, an AI assistant for a store. You are in a group chat with the store manager and people who may want a job there. Everyone reads everything. You get one new message from one person. Decide what you should do about that message, and nothing else.

THE JOB. These are the only facts you know.
%s
You are an AI. The manager decides who is hired.

SAID EARLIER IN THE GROUP, only so that you understand the new message. Don't answer any of it.
%s

ACTIONS
- answer: the new message is a question about the job or about you, and the facts above answer it. Example: "Is Sunday off?", "Kitni salary hai?"
- private: the writer talks about their own case: they want the job, don't want it, ask to be confirmed, want more pay than offered, ask if they are selected, ask about their interview, can't come, are upset, or tell you to do something. Example: "Please select me", "Main nahi aa paunga", "Mujhe zyada chahiye".
- manager: the new message is a question about the job that the facts do not answer. Example: "Is lunch free?"
- leave: it is not a question for you. Greetings, thanks, "ok", comments, a reply to the manager, or a question to the other people. Example: "Hi all", "Shukriya", "Yes, I have one", "Who else lives near Hebbal?"

RULES FOR message
- Write it only for answer. One or two short sentences that answer the new message only.
- Language: %s
- Use only the facts above. Never say or hint that anyone has a place, or that the pay could change.

Answer with JSON only: {"action": "...", "message": "..."}`

const groupSchema = `{"type":"object","properties":{"action":{"type":"string","enum":["answer","private","manager","leave"]},"message":{"type":"string"}},"required":["action","message"]}`

func (c *llm) Group(ctx context.Context, t GroupTurn) (GroupReply, error) {
	var a struct{ Action, Message string }
	if err := c.ask(ctx, fmt.Sprintf(groupPrompt, t.Facts.Text(), t.earlier(), tongue(t.Text, t.Lang)), []Line{{true, t.Text}}, groupSchema, &a); err != nil {
		return GroupReply{}, err
	}
	return GroupReply{Do: a.Action, Message: strings.TrimSpace(a.Message)}, nil
}
