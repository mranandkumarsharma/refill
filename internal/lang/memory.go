package lang

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Ollama keeps old chats in memory next to the model, and lets them pile up:
// this model needs 8 GB, and reached 27 GB after a few thousand messages. So
// Refill watches the size, and has the model dropped and loaded afresh, which
// takes about five seconds. It does that in a quiet moment if it can.
const (
	tidyAt = 10 << 30 // above this, tidy up when nobody is waiting
	mostAt = 11 << 30 // above this, tidy up now
	quiet  = 4 * time.Second
)

// Keeper is a model that takes up this machine's memory.
type Keeper interface {
	Tend(ctx context.Context) // keeps it small, until ctx ends
	Release()                 // gives all of it back
}

func (c *llm) base() string { return strings.TrimSuffix(c.url, "/api/chat") }

// size is how much memory the model takes, or 0 if it isn't loaded.
func (c *llm) size(ctx context.Context) int64 {
	r, err := http.NewRequestWithContext(ctx, "GET", c.base()+"/api/ps", nil)
	if err != nil {
		return 0
	}
	res, err := c.http.Do(r)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	var a struct {
		Models []struct {
			Name string
			Size int64
		}
	}
	json.NewDecoder(res.Body).Decode(&a)
	for _, m := range a.Models {
		if m.Name == c.model || m.Name == c.model+":latest" {
			return m.Size
		}
	}
	return 0
}

// drop unloads the model, once the replies being read are done.
func (c *llm) drop() {
	c.gate.Lock()
	defer c.gate.Unlock()
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	body, _ := json.Marshal(map[string]any{"model": c.model, "keep_alive": 0})
	r, err := http.NewRequestWithContext(ctx, "POST", c.base()+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return
	}
	res, err := c.http.Do(r)
	if err != nil {
		return
	}
	res.Body.Close()
	for ctx.Err() == nil && c.size(ctx) > 0 {
		time.Sleep(100 * time.Millisecond)
	}
}

func (c *llm) Tend(ctx context.Context) {
	if !c.local {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		n, idle := c.size(ctx), time.Since(time.UnixMilli(c.used.Load())) > quiet
		if n > mostAt || n > tidyAt && idle {
			c.drop()
		}
	}
}

func (c *llm) Release() {
	if c.local {
		c.drop()
	}
}
