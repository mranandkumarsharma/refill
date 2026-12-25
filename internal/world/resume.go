package world

import (
	"fmt"
	"math/rand/v2"
	"time"
)

// Resume is what a person sent when they applied. It has no photo, age, caste,
// religion or marital status: the job doesn't need them.
type Resume struct {
	Headline  string   `json:"headline"`
	Jobs      []Job    `json:"jobs"`
	School    string   `json:"school"`
	Skills    []string `json:"skills"`
	Languages []string `json:"languages"`
	Shifts    string   `json:"shifts"`
}

type Job struct {
	Title string `json:"title"`
	Place string `json:"place"`
	From  string `json:"from"`
	To    string `json:"to"`
	Did   string `json:"did"`
}

// Employers are described, not named, so that no real business is claimed.
var past = map[string][]Job{
	"Sales Associate": {
		{Title: "Sales Associate", Place: "Clothing showroom", Did: "Helped customers choose, kept the racks in order and closed the counter at night."},
		{Title: "Billing Executive", Place: "Supermarket", Did: "Ran the billing counter, handled cash and UPI, and matched the till at the end of the shift."},
		{Title: "Store Helper", Place: "Footwear shop", Did: "Fetched sizes from the stockroom, unpacked deliveries and put up offer boards."},
		{Title: "Promoter", Place: "Electronics shop", Did: "Showed phones and accessories to walk-in customers and noted the day's sales."},
	},
	"Delivery Executive": {
		{Title: "Delivery Executive", Place: "Food delivery service", Did: "Delivered orders by bike in the evening rush and collected cash payments."},
		{Title: "Courier", Place: "Parcel company", Did: "Delivered and picked up parcels on a fixed route, with signatures for each."},
		{Title: "Delivery Helper", Place: "Furniture store", Did: "Loaded the van, delivered to homes and helped with fitting."},
	},
	"Warehouse Associate": {
		{Title: "Picker and Packer", Place: "Online shopping warehouse", Did: "Picked orders with a scanner, packed them and checked the labels."},
		{Title: "Loader", Place: "Grocery warehouse", Did: "Loaded and unloaded trucks, and stacked goods safely."},
		{Title: "Stock Assistant", Place: "Medicine distributor", Did: "Counted stock, kept the register and set aside expired items."},
	},
}

var skills = map[string][]string{
	"Sales Associate":     {"Billing software", "Handling cash and UPI", "Talking to customers", "Arranging displays", "Stock counting"},
	"Delivery Executive":  {"Two-wheeler licence", "Own two-wheeler", "Finding addresses with maps", "Collecting cash", "Basic bike repair"},
	"Warehouse Associate": {"Barcode scanner", "Packing and labelling", "Safe lifting", "Stock register", "Hand pallet truck"},
}

// ResumeOf makes the same invented resume for the same person and month.
func ResumeOf(p Person, seed uint64, now time.Time) Resume {
	r := rand.New(rand.NewPCG(seed, 1000+uint64(p.ID)))
	out := Resume{
		School: []string{"10th pass", "12th pass, Commerce", "12th pass, Arts", "ITI certificate", "B.Com", "BA, second year completed"}[r.IntN(6)],
		Shifts: map[string]string{"day": "Day shifts", "night": "Night shifts", "any": "Any shift"}[p.Shift],
	}
	if out.Languages = []string{"English", "Kannada", "Hindi"}; p.Lang == "hi" {
		out.Languages = []string{"Hindi", "Kannada", "English (basic)"}
	}
	s := skills[p.Role]
	for _, i := range r.Perm(len(s))[:3] {
		out.Skills = append(out.Skills, s[i])
	}
	if p.Role == "Delivery Executive" { // the job needs both, so the resume says so
		out.Skills = append(s[:2:2], s[2+r.IntN(3)])
	}
	jobs, months := past[p.Role], 0
	end := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -2-r.IntN(5), 0)
	n := 1 + r.IntN(3)
	if r.IntN(100) < 12 {
		n = 0
	}
	for _, i := range r.Perm(len(jobs))[:n] {
		j, m := jobs[i], 5+r.IntN(22)
		start := end.AddDate(0, -m, 0)
		j.Place += ", " + areas[r.IntN(len(areas))]
		j.From, j.To = start.Format("Jan 2006"), end.Format("Jan 2006")
		out.Jobs = append(out.Jobs, j)
		months += m
		end = start.AddDate(0, -r.IntN(4), 0)
	}
	switch {
	case n == 0:
		out.Headline = "Looking for a first job"
	case months < 12:
		out.Headline = fmt.Sprintf("%d months of experience", months)
	case months < 24:
		out.Headline = "Over a year of experience"
	default:
		out.Headline = fmt.Sprintf("Over %d years of experience", months/12)
	}
	return out
}
