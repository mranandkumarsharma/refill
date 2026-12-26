package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOnlyThisPageMayAsk(t *testing.T) {
	h := guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	for _, c := range []struct {
		name, method, host, origin, kind string
		want                             int
	}{
		{"the page", "POST", "127.0.0.1:8790", "http://127.0.0.1:8790", "application/json", 200},
		{"another site", "POST", "127.0.0.1:8790", "https://evil.example", "application/json", 403},
		{"a site renamed to this machine", "GET", "evil.example:8790", "", "", 403},
		{"a plain form", "POST", "localhost:8790", "", "text/plain", 415},
	} {
		r := httptest.NewRequest(c.method, "/", strings.NewReader("{}"))
		r.Host = c.host
		r.Header.Set("Content-Type", c.kind)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, r); w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		}
	}
	// A picture on another site, whose address is this machine's voice.
	for from, want := range map[string]int{"cross-site": 403, "same-site": 403, "same-origin": 200, "none": 200} {
		r := httptest.NewRequest("GET", "/api/voice?text=hello", nil)
		r.Host = "127.0.0.1:8790"
		r.Header.Set("Sec-Fetch-Site", from)
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, r); w.Code != want {
			t.Errorf("from %s: %d, want %d", from, w.Code, want)
		}
	}
}
