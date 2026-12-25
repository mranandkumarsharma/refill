package web

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// calls introduces the two browsers in a room to each other. The call itself
// runs straight between them, so it goes on if this server dies. Each page
// sends all it has every time, so nothing here needs saving.
type calls struct {
	mu    sync.Mutex
	rooms map[int64]*[2]side
}

type side struct {
	Me   string          `json:"me"`   // this page
	To   string          `json:"to"`   // the page it is for
	Call string          `json:"call"` // which try this is
	SDP  json.RawMessage `json:"sdp"`
	Mic  bool            `json:"mic"`
	Cam  bool            `json:"cam"`
	Left bool            `json:"left"` // this page is going
	seen time.Time
}

// meet keeps one side and returns the other, if it is there.
func (c *calls) meet(conv int64, who int, s side, now time.Time) *side {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rooms == nil {
		c.rooms = map[int64]*[2]side{}
	}
	r := c.rooms[conv]
	if r == nil {
		r = &[2]side{}
		c.rooms[conv] = r
	}
	s.seen = now
	switch {
	case s.Left && s.Me == r[who].Me:
		r[who] = side{}
	case !s.Left && s.Me != "": // a page that is only looking has no name yet
		r[who] = s
	}
	if o := r[1-who]; o.Me != "" && now.Sub(o.seen) < 5*time.Second {
		return &o
	}
	return nil
}

func (s *Server) room(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID  int    `json:"id"`
		Key string `json:"key"`
		side
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		http.Error(w, "not valid JSON", http.StatusBadRequest)
		return
	}
	v, err := s.Engine.Room(in.ID, in.Key)
	if err != nil {
		reply(w, nil, err)
		return
	}
	who := 0
	if in.Key != "" {
		who = 1
	}
	conv := v["conv"].(int64)
	if who == 1 {
		delete(v, "conv")
	}
	reply(w, map[string]any{"room": v, "other": s.calls.meet(conv, who, in.side, time.Now())}, nil)
}
