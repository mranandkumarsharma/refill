package lang

import (
	"context"
	"testing"
)

// act is a model that always picks the same thing.
type act struct {
	fake
	r Reply
}

func (a act) Act(context.Context, Turn) (Reply, error) { return a.r, nil }

// "Ok" at the start of a sentence isn't a yes to the job.
func TestThinkingItOverIsNotAYes(t *testing.T) {
	for _, said := range []string{"Ok let me think", "Haan soch ke bataunga", "ok I will tell you tomorrow", "Sure, let me ask my wife first", "Theek hai, ghar pe pooch ke batata hoon", "ok but not sure", "ok maybe"} {
		for name, m := range map[string]Model{"rules": nil, "later": act{r: Reply{Intent: Later}}, "unclear": act{r: Reply{Intent: Unclear}}, "yes": act{r: Reply{Intent: Yes}}} {
			got := Read(context.Background(), m, Turn{Facts: Sample, Lang: "en", State: "asked", History: []Line{{true, said}}})
			if got.Intent == Yes || got.Intent == No {
				t.Errorf("%q, %s: read as %s", said, name, got.Intent)
			}
		}
	}
}

func TestLaughingIsNotAYes(t *testing.T) {
	if got := ReplyByRules("ha ha good joke", 22000); got.Intent != Unclear {
		t.Errorf("%+v", got)
	}
}

// Digits that can't be a month's pay, like a PIN code, aren't a demand.
func TestAPinCodeIsNotPay(t *testing.T) {
	if got := ReplyByRules("yes, I live in 560066", 22000); got.Intent == AskPay {
		t.Errorf("%+v", got)
	}
}
