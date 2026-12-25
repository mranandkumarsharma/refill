package lang

import (
	"context"
	"testing"
)

func TestPayIsNotPeople(t *testing.T) {
	for said, want := range map[string]Note{
		"no I want the salary to be 20000":           {Pay: 20000},
		"make the salary 20k":                        {Pay: 20000},
		"20 thousand":                                {Pay: 20000},
		"20 hazaar karo":                             {Pay: 20000},
		"sorry, 20 hajar":                            {Pay: 20000},
		"salary 20,000 kar do":                       {Pay: 20000},
		"pay 20 only":                                {Pay: 20000},
		"give them a salary of 20000":                {Pay: 20000},
		"change that one to 20000":                   {Pay: 20000},
		"2 people at 20000":                          {Pay: 20000, Count: 2},
		"I need 2 delivery guys at 23k from Tuesday": {Pay: 23000, Count: 2, Role: "Delivery Executive", Day: "Tuesday"},
		"a sales person":                             {Count: 1, Role: "Sales Associate"},
		"just one is enough":                         {Count: 1},
		"make it 3":                                  {Count: 3},
		"give me a minute":                           {},
		"20 thousand is too low, make it 21500":      {Pay: 21500},
		"make it 21500, not 20000":                   {Pay: 21500},
		"change it from 21000 to 20000":              {Pay: 20000},
		"give 5000 more":                             {},
		"make the shift 8 to 5":                      {Shift: "8 am to 5 pm"},
		"shift 8 to 5":                               {Shift: "8 am to 5 pm"},
		"pay 22000":                                  {Pay: 22000},
		"2 to 3 people":                              {Count: 2},
		"timing 10 se 7 kar do":                      {Shift: "10 am to 7 pm"},
		"3 sales staff, 9:30 am to 6 pm":             {Count: 3, Role: "Sales Associate", Shift: "9:30 am to 6 pm"},
		"night shift, 10 pm to 6 am":                 {Shift: "10 pm to 6 am"},
		"shift 2 to 10":                              {Shift: "2 pm to 10 pm"},
		"shift 9 pm to 6":                            {Shift: "9 pm to 6 am"},
	} {
		if got := NoteByRules(said); got != want {
			t.Errorf("%q: %+v, want %+v", said, got, want)
		}
	}
}

func TestShiftKind(t *testing.T) {
	for shift, want := range map[string]string{"10 am to 7 pm": "day", "2 pm to 10 pm": "day", "10 pm to 6 am": "night", "6:30 pm to 2 am": "night", "12 am to 8 am": "night"} {
		if got := ShiftKind(shift); got != want {
			t.Errorf("%s: %s", shift, got)
		}
	}
}

func TestTermsCanChangeUntilYes(t *testing.T) {
	d := Desk{Phase: "asking", Shown: true}
	for _, c := range []struct{ said, model, want string }{
		{"no I want the salary to be 20000", "reply", "request"},
		{"no I want the salary to be 20000", "refuse", "request"},
		{"no, 20000", "start", "request"},
		{"yes but at 20000", "start", "request"},
		{"can you make the pay 20000?", "reply", "request"},
		{"no, from Tuesday", "reply", "request"},
		{"why is the pay 21000?", "reply", "reply"},
		{"should I pay 20000?", "reply", "reply"},
		{"yes", "start", "start"},
		{"make the shift 8 to 5", "reply", "request"},
	} {
		d.History = []Line{{true, c.said}}
		if got := ReadManager(context.Background(), fake{c: Command{Do: c.model, Message: "I cannot change the pay."}}, d); got.Do != c.want {
			t.Errorf("%q, model says %s: %s, want %s", c.said, c.model, got.Do, c.want)
		}
	}
	d.Phase, d.History = "running", []Line{{true, "make the salary 20000"}}
	if got := ReadManager(context.Background(), fake{c: Command{Do: "reply", Message: "That can't change now."}}, d); got.Do != "reply" {
		t.Errorf("the terms changed after people were messaged: %+v", got)
	}
}

func TestDistanceIsNotPay(t *testing.T) {
	for said, want := range map[string]int{"25 km door hai": 0, "it is 30 km away": 0, "25k chahiye": 25000, "25 k milega?": 25000, "25 kar do": 0, "25 hazaar": 25000} {
		if got := Amount(said); got != want {
			t.Errorf("%q: %d, want %d", said, got, want)
		}
	}
	if r := ReplyByRules("25 km door hai", 22000); r.Intent == AskPay {
		t.Error("a distance was taken for a pay demand")
	}
}
