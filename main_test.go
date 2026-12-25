package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestRealKills runs the real program and sends it SIGKILL while it works.
func TestRealKills(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "refill")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	const url = "http://127.0.0.1:8797"
	var p *exec.Cmd
	start := func() {
		p = exec.Command(bin, "serve", "-port", "8797", "-data", dir, "-speed", "1500")
		p.Env = append(os.Environ(), "REFILL_LLM=none", "REFILL_VOICE=none")
		p.Stderr = os.Stderr
		if err := p.Start(); err != nil {
			t.Fatal(err)
		}
	}
	start()
	defer func() { p.Process.Kill(); p.Wait() }()
	post := func(path, body string) error {
		r, err := http.Post(url+path, "application/json", strings.NewReader(body))
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if b, _ := io.ReadAll(r.Body); r.StatusCode != 200 {
			return fmt.Errorf("%s: %d %s", path, r.StatusCode, bytes.TrimSpace(b))
		}
		return nil
	}
	type state struct {
		Refill []struct{ Status string }
		Seats  []struct {
			Status string
			Conv   int
		}
		Approvals []struct{ ID, Pay int }
		Meta      []struct{ Starts int }
		Twice     int
	}
	get := func() (s state, err error) {
		r, err := http.Get(url + "/api/state")
		if err != nil {
			return s, err
		}
		defer r.Body.Close()
		return s, json.NewDecoder(r.Body).Decode(&s)
	}
	wait := func() {
		for i := 0; ; i++ {
			if _, err := get(); err == nil {
				return
			} else if i > 200 {
				t.Fatal(err)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	wait()
	for _, say := range []string{"Two sales staff left, need them by Monday, same as last time", "yes"} {
		if err := post("/api/hear", fmt.Sprintf(`{"text":%q}`, say)); err != nil {
			t.Fatal(err)
		}
	}
	const kills = 8
	began := time.Now()
	for n := 0; ; {
		if n < kills {
			time.Sleep(time.Duration(90+70*n) * time.Millisecond)
			p.Process.Signal(syscall.SIGKILL)
			p.Wait()
			start()
			wait()
			n++
		}
		s, err := get()
		if err != nil {
			t.Fatal(err)
		}
		if s.Twice > 0 {
			t.Fatalf("after %d kills, %d people were messaged twice", n, s.Twice)
		}
		if s.Refill[0].Status == "filled" {
			if n < kills || s.Meta[0].Starts != kills+1 {
				t.Fatalf("finished after %d kills and %d starts", n, s.Meta[0].Starts)
			}
			return
		}
		if n == kills { // now act as the manager
			for _, a := range s.Approvals {
				post("/api/approve", fmt.Sprintf(`{"id":%d,"pay":%d,"yes":true}`, a.ID, a.Pay))
			}
			for _, x := range s.Seats {
				if x.Status == "held" {
					post("/api/decide", fmt.Sprintf(`{"id":%d,"yes":true}`, x.Conv))
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		if time.Since(began) > 50*time.Second {
			t.Fatalf("not finished: %+v", s)
		}
	}
}
