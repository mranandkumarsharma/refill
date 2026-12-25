package lang

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A pretend Ollama that has grown too big.
func TestMemoryIsGivenBack(t *testing.T) {
	var size, dropped, reading, cut atomic.Int64
	size.Store(20 << 30)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ps":
			if size.Load() == 0 {
				fmt.Fprint(w, `{"models":[]}`)
				return
			}
			fmt.Fprintf(w, `{"models":[{"name":"m","size":%d}]}`, size.Load())
		case "/api/generate":
			var in struct {
				KeepAlive *int `json:"keep_alive"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			if in.KeepAlive == nil || *in.KeepAlive != 0 {
				t.Error("this would load the model, not drop it")
			}
			cut.Add(reading.Load())
			dropped.Add(1)
			size.Store(0)
			fmt.Fprint(w, `{}`)
		case "/api/chat":
			reading.Add(1)
			time.Sleep(2500 * time.Millisecond)
			reading.Add(-1)
			fmt.Fprint(w, `{"message":{"content":"{\"action\":\"accept\"}"}}`)
		}
	}))
	defer s.Close()
	c := &llm{model: "m", local: true, url: s.URL + "/api/chat", http: s.Client(), slots: make(chan struct{}, 2)}
	ctx, stop := context.WithTimeout(context.Background(), 6*time.Second)
	defer stop()
	go c.Tend(ctx)
	if got, err := c.Act(ctx, turn("Yes")); err != nil || got.Intent != Yes {
		t.Errorf("the reply being read was lost: %v %v", got, err)
	}
	for ctx.Err() == nil && dropped.Load() == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if dropped.Load() != 1 || cut.Load() != 0 {
		t.Errorf("dropped %d times, with %d replies cut off", dropped.Load(), cut.Load())
	}
	size.Store(8 << 30) // loaded again, and small: left alone until the end
	time.Sleep(2500 * time.Millisecond)
	if dropped.Load() != 1 {
		t.Error("dropped while small")
	}
	c.Release()
	if dropped.Load() != 2 || strings.Contains(c.base(), "chat") {
		t.Error("not given back at the end")
	}
}
