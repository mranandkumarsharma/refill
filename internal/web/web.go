// Package web is the screen and its small API, for this machine only.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"refill/internal/engine"
	"refill/internal/voice"
)

//go:embed static
var files embed.FS

// ExitReset tells the supervisor to clear the demo data and start again.
const ExitReset = 3

type Server struct {
	Engine *engine.Engine
	Speed  int64
	Exit   func(code int)
	Voice  *voice.Voice
	calls  calls
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(files, "static")
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.Engine.View()
		if err == nil {
			v["speed"] = s.Speed
			v["voices"] = []string{}
			if s.Voice != nil && s.Voice.Ready() {
				v["voices"] = voice.Names
			}
		}
		reply(w, v, err)
	})
	mux.HandleFunc("GET /api/chat", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("conv"))
		v, err := s.Engine.Thread(id)
		reply(w, v, err)
	})
	mux.HandleFunc("GET /api/voice", func(w http.ResponseWriter, r *http.Request) {
		text := strings.TrimSpace(r.URL.Query().Get("text"))
		if text == "" || len(text) > 1500 {
			http.Error(w, "say something short", http.StatusBadRequest)
			return
		}
		if s.Voice == nil {
			http.Error(w, voice.ErrNone.Error(), http.StatusServiceUnavailable)
			return
		}
		b, err := s.Voice.Say(text, r.URL.Query().Get("voice"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(b)
	})
	mux.HandleFunc("GET /room", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, static, "room.html") })
	mux.HandleFunc("POST /api/room", s.room)
	post := func(path string, f func(ctx context.Context, in input) error) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			var in input
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
				http.Error(w, "not valid JSON", http.StatusBadRequest)
				return
			}
			reply(w, map[string]bool{"ok": true}, f(r.Context(), in))
		})
	}
	post("/api/hear", func(ctx context.Context, in input) error {
		text := strings.TrimSpace(in.Text)
		if text == "" || len(text) > 1000 {
			return errors.New("say something short")
		}
		return s.Engine.Hear(ctx, text, in.ID)
	})
	post("/api/approve", func(_ context.Context, in input) error { return s.Engine.Approve(in.ID, in.Pay, in.Yes) })
	post("/api/decide", func(_ context.Context, in input) error { return s.Engine.Decide(in.ID, in.Yes) })
	post("/api/write", func(_ context.Context, in input) error {
		text := strings.TrimSpace(in.Text)
		if text == "" || len(text) > 1000 {
			return errors.New("write something short")
		}
		if in.Yes {
			return s.Engine.WriteAsManager(in.ID, text)
		}
		return s.Engine.WriteAsThem(in.ID, text)
	})
	post("/api/group", func(_ context.Context, in input) error {
		text := strings.TrimSpace(in.Text)
		if text == "" || len(text) > 1000 {
			return errors.New("write something short")
		}
		return s.Engine.WriteInGroup(in.ID, text)
	})
	post("/api/stop", func(context.Context, input) error { return s.Engine.Stop() })
	post("/api/cancel-one", func(context.Context, input) error { return s.Engine.CancelOne() })
	// The demo's kill switch is a real SIGKILL: no clean-up code can run.
	post("/api/kill", func(context.Context, input) error {
		time.AfterFunc(30*time.Millisecond, func() { syscall.Kill(os.Getpid(), syscall.SIGKILL) })
		return nil
	})
	post("/api/reset", func(context.Context, input) error {
		time.AfterFunc(30*time.Millisecond, func() { s.Exit(ExitReset) })
		return nil
	})
	return guard(mux)
}

type input struct {
	Text string `json:"text"`
	ID   int    `json:"id"`
	Pay  int    `json:"pay"`
	Yes  bool   `json:"yes"`
}

// guard keeps other websites out: only this page, on this machine, may ask.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := strings.Cut(r.Host, ":")
		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "this machine only", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "this page only", http.StatusForbidden)
			return
		}
		// A picture or a sound on another site sends no Origin. Browsers say this.
		if from := r.Header.Get("Sec-Fetch-Site"); from != "" && from != "same-origin" && from != "none" && strings.HasPrefix(r.URL.Path, "/api/") {
			http.Error(w, "this page only", http.StatusForbidden)
			return
		}
		if r.Method == "POST" && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "JSON only", http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; media-src 'self' blob:; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, engine.ErrGone) {
			code = http.StatusConflict
		} else if errors.Is(err, engine.ErrOver) || errors.Is(err, engine.ErrPay) || errors.Is(err, engine.ErrFull) || errors.Is(err, engine.ErrLeft) {
			code = http.StatusUnprocessableEntity
		} else if errors.Is(err, engine.ErrRoom) {
			code = http.StatusNotFound
		}
		http.Error(w, err.Error(), code)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
