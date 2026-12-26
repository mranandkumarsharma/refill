package lang

import (
	"fmt"
	"regexp"
	"strings"
)

// Facts are the only things a message may state. They come from the database.
type Facts struct {
	Name, Role, Area, Shift, Start, Interview string
	Room                                      string // their link to the interview
	Details                                   string // anything else that is true of the job
	Pay, Openings                             int
	Topics                                    []string
}

// Text is the job as the model is told it.
func (f Facts) Text() string {
	return fmt.Sprintf("Role: %s. Places open: %d. Store: %s. Shift: %s. Pay: %s a month before deductions. Starts: %s. %s",
		f.Role, f.Openings, f.Area, f.Shift, Rupees(f.Pay), short(f.Start), f.Details)
}

// short drops the year from "Mon 28 Dec 2026".
func short(day string) string {
	if w := strings.Fields(day); len(w) == 4 {
		return strings.Join(w[:3], " ")
	}
	return day
}

func Rupees(n int) string {
	s := fmt.Sprint(n)
	if len(s) > 3 {
		h, t := s[:len(s)-3], s[len(s)-3:]
		for len(h) > 2 {
			t, h = h[len(h)-2:]+","+t, h[:len(h)-2]
		}
		s = h + "," + t
	}
	return "₹" + s
}

var devanagari = regexp.MustCompile(`[\x{0900}-\x{097F}]`)

// Tongue is the language of a message, or was if the words don't tell.
func Tongue(text, was string) string {
	s := clean(text)
	switch {
	case devanagari.MatchString(text), has(s, "hai", "hain", "kya", "nahi", "nahin", "mein", "haan", "chahiye", "karo", "kar", "ka", "ki", "ke", "ko", "toh", "bhai", "mujhe", "main", "kitna", "kitni", "kab", "kahan", "aap", "theek", "raha", "hoon", "milega", "bhi"):
		return "hi"
	case has(s, "the", "is", "are", "what", "when", "where", "i", "i'm", "do", "does", "can", "will", "my", "you", "how", "not", "for", "and"):
		return "en"
	}
	return was
}

// Say writes one message to a candidate, in English or in Hindi as people
// type it on a phone.
func Say(lang, kind string, f Facts) string {
	hi := lang == "hi"
	pick := func(en, h string) string {
		if hi {
			return h
		}
		return en
	}
	pay := Rupees(f.Pay)
	f.Name, _, _ = strings.Cut(f.Name, " ")
	f.Start = short(f.Start)
	switch kind {
	case "invite":
		open := "places are"
		if f.Openings == 1 {
			open = "place is"
		}
		return fmt.Sprintf(pick(
			"Hi %s, this is Arya, an AI assistant for the store where you applied before. %d %s "+open+" open in %s: %s a month, %s, starting %s. We are asking a few people. Are you interested?",
			"Namaste %s, main Arya hoon, us store ki AI assistant jahan aapne pehle apply kiya tha. %d %s ki jagah khaali hai, %s mein: %s mahina, %s, %s se. Hum kuch aur logon se bhi pooch rahe hain. Kya aap interested hain?"),
			f.Name, f.Openings, f.Role, f.Area, pay, f.Shift, f.Start)
	case "nudge":
		return pick("Hi "+f.Name+", just checking once: are you interested in the job? If not, no problem.",
			f.Name+" ji, ek baar pooch rahi hoon: kya aap is job mein interested hain? Nahi, toh bhi koi baat nahi.")
	case "clarify":
		return pick("Just to be sure: this job pays "+pay+" a month. Would you like it, yes or no?",
			"Ek baar confirm kar dijiye: is job ki salary "+pay+" mahina hai. Chahiye, haan ya nahi?")
	case "wait":
		return pick("Of course, take your time. Message me when you've decided.", "Zaroor, aaram se soch lijiye. Decide karke mujhe message kar dijiye.")
	case "handover":
		return pick("I'm an AI, so I've passed your message to the store's team to read.", "Main AI hoon, isliye aapka message store ki team ko dikha diya hai.")
	case "answer", "info":
		var a []string
		for _, t := range f.Topics {
			switch t {
			case "pay":
				a = append(a, pick("The pay is "+pay+" a month before deductions.", "Salary "+pay+" mahina hai, deductions se pehle."))
			case "shift":
				a = append(a, pick("The shift is "+f.Shift+".", "Shift "+f.Shift+" hai."))
			case "location":
				a = append(a, pick("The store is in "+f.Area+".", "Store "+f.Area+" mein hai."))
			case "link":
				a = append(a, pick("Your interview is a video call on "+f.Interview+". Join here: "+f.Room, "Aapka interview video call par hai, "+f.Interview+". Yahan se join karein: "+f.Room))
			case "still_on":
				a = append(a, pick("Your interview is still on: a video call on "+f.Interview+". If you can't come, just write \"cancel\".", "Aapka interview pakka hai: video call, "+f.Interview+". Na aa payein toh bas \"cancel\" likh dijiye."))
			case "still_hired":
				a = append(a, pick("You still have the job, from "+f.Start+". If you can't start, just write \"cancel\".", "Aapki job pakki hai, "+f.Start+" se. Na aa payein toh bas \"cancel\" likh dijiye."))
			case "ai":
				a = append(a, pick("I'm an AI. The store manager decides who is hired.", "Main AI hoon. Kisko lena hai, yeh store manager decide karte hain."))
			}
		}
		if len(a) == 0 {
			a = append(a, pick("I don't know that. The manager can tell you at the interview.", "Yeh mujhe nahi pata. Manager interview mein bata denge."))
		}
		if kind == "answer" {
			a = append(a, pick("Would you like to go ahead?", "Kya aap aage badhna chahenge?"))
		}
		return strings.Join(a, " ")
	case "confirm":
		return fmt.Sprintf(pick("Good news %s, a place is held for you at %s a month. Your interview with the manager is a video call on %s. Tell me if you can't come. Join here: %s",
			"%s ji, aapke liye ek jagah rakhi hai, %s mahina. Manager ke saath interview video call par hai: %s. Na aa payein toh bata dijiye. Yahan se join karein: %s"), f.Name, pay, f.Interview, f.Room)
	case "extra":
		return fmt.Sprintf(pick("Hi %s, the manager would like to interview you too. It's a video call on %s. They are seeing more people than there are places, so a place isn't promised. Tell me if you can't come. Join here: %s",
			"%s ji, manager aapka bhi interview lena chahte hain. Video call: %s. Jagah se zyada logon ka interview ho raha hai, isliye jagah abhi pakki nahi hai. Na aa payein toh bata dijiye. Yahan se join karein: %s"), f.Name, f.Interview, f.Room)
	case "from_group":
		return pick("Hi "+f.Name+", I saw your message in the group. Pay, places and interviews are private, so let's talk here. What would you like to tell me?",
			f.Name+" ji, group mein aapka message dekha. Salary, jagah aur interview ki baat private hai, isliye yahin karte hain. Bataiye?")
	case "group_private":
		return pick(f.Name+", let's talk about that in your own chat, not here.", f.Name+" ji, iske baare mein aapki apni chat mein baat karte hain, yahan nahi.")
	case "group_unknown":
		return pick("I don't have that detail. The manager can answer here.", "Yeh detail mere paas nahi hai. Manager yahan bata sakte hain.")
	case "backup":
		return pick("Thank you. All places are held right now, so you are on the waiting list. I'll message you either way.",
			"Dhanyavaad. Abhi saari jagah bhar gayi hain, aap waiting list mein hain. Jo bhi ho, main bataungi.")
	case "promote":
		return fmt.Sprintf(pick("Hi %s, a place has opened, at %s a month. Do you still want it?",
			"%s ji, ek jagah khaali hui hai, %s mahina. Kya aap abhi bhi interested hain?"), f.Name, pay)
	case "checking":
		return pick("I'll check that pay with the manager. It isn't agreed yet.", "Main manager se is salary ke baare mein poochti hoon. Abhi pakka nahi hai.")
	case "pay_no":
		return fmt.Sprintf(pick("The manager can't go above %s. Are you still interested? It's fine if not.",
			"Manager %s se zyada nahi de sakte. Kya aap phir bhi interested hain? Nahi, toh koi baat nahi."), pay)
	case "released":
		return pick("Thank you for your time. The manager won't be going ahead this time. You stay on the list for future jobs.",
			"Aapke samay ke liye dhanyavaad. Is baar manager aage nahi badh rahe. Aage ki jobs ke liye aap list mein hain.")
	case "hired":
		return fmt.Sprintf(pick("Congratulations %s! The manager has confirmed you. You start on %s, %s, at %s a month.",
			"Badhai ho %s ji! Manager ne aapko confirm kar diya. Aap %s se shuru karenge, %s, %s mahina."), f.Name, f.Start, f.Shift, pay)
	case "closed":
		return pick("The places are filled now. You stay on the list for future jobs.",
			"Saari jagah bhar gayi hain. Aage ki jobs ke liye aap list mein hain.")
	case "bye":
		return pick("No problem, thank you for telling me.", "Koi baat nahi, batane ke liye dhanyavaad.")
	}
	return ""
}
