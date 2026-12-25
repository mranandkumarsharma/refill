// Refill turns one voice note into a filled position.
//
//	refill            start it and open http://127.0.0.1:8790
//	refill compare    Refill against calling down the list, in simulation
//	refill eval       how well the model reads labelled replies
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"refill/internal/engine"
	"refill/internal/lang"
	"refill/internal/sim"
	"refill/internal/voice"
	"refill/internal/web"
	"refill/internal/world"
)

const exitSetup = 2 // something the user must fix; restarting won't help

func main() {
	log.SetFlags(log.Ltime)
	cmd, args := "", os.Args[1:]
	if len(args) > 0 && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	fl := flag.NewFlagSet("refill", flag.ExitOnError)
	port := fl.Int("port", 8790, "port on 127.0.0.1")
	data := fl.String("data", "data", "folder for the two databases")
	speed := fl.Int64("speed", 100, "how many times faster than real life people reply")
	seed := fl.Uint64("seed", 336, "which 200 invented people to use, for new data")
	verbose := fl.Bool("v", false, "eval: show every reply")
	only := fl.String("only", "", "eval: only replies, manager or group")
	fl.Parse(args)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "":
		os.Exit(supervise(ctx, args, *data))
	case "serve":
		if err := serve(ctx, *port, *data, *speed, *seed); err != nil {
			log.Print(err)
			os.Exit(exitSetup)
		}
	case "compare":
		if err := sim.Compare(ctx, os.Stdout, 200); err != nil {
			log.Fatal(err)
		}
	case "eval":
		m, err := lang.FromEnv(ctx)
		if err != nil {
			log.Fatal(err)
		}
		if k, ok := m.(lang.Keeper); ok {
			go k.Tend(ctx)
			defer k.Release()
		}
		for name, f := range map[string]func(context.Context, lang.Model, io.Writer, bool){"replies": lang.Eval, "manager": lang.EvalManager, "group": lang.EvalGroup} {
			if *only == "" || *only == name {
				f(ctx, m, os.Stdout, *verbose)
			}
		}
	default:
		log.Fatalf("unknown command %q: use compare or eval, or nothing to start", cmd)
	}
}

// supervise keeps the server running, whatever kills it.
func supervise(ctx context.Context, args []string, data string) int {
	self, err := os.Executable()
	if err != nil {
		log.Print(err)
		return 1
	}
	fast := 0
	for {
		c := exec.Command(self, append([]string{"serve"}, args...)...)
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		began := time.Now()
		if err := c.Start(); err != nil {
			log.Print(err)
			return 1
		}
		done := context.AfterFunc(ctx, func() { c.Process.Signal(syscall.SIGTERM) })
		c.Wait()
		done()
		code := c.ProcessState.ExitCode()
		if ctx.Err() != nil || code == 0 || code == exitSetup {
			return max(code, 0)
		}
		if code == web.ExitReset {
			for _, db := range []string{"refill.db", "world.db"} {
				for _, end := range []string{"", "-wal", "-shm"} {
					os.Remove(filepath.Join(data, db+end))
				}
			}
			continue
		}
		if fast++; time.Since(began) > 3*time.Second {
			fast = 0
		}
		if fast > 5 {
			log.Print("The server keeps stopping, so I've given up. The reason is above.")
			return 1
		}
		log.Print("The server was killed. Starting it again in 2 seconds.")
		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
			return 0
		}
	}
}

func serve(ctx context.Context, port int, data string, speed int64, seed uint64) error {
	if speed < 1 {
		return errors.New("-speed must be 1 or more")
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	model, err := lang.FromEnv(ctx)
	if err != nil {
		return fmt.Errorf("%w\nStart Ollama, or set REFILL_LLM=none to run on the rules alone", err)
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return err
	}
	w, err := world.Open(filepath.Join(data, "world.db"), seed, speed)
	if err != nil {
		return err
	}
	defer w.Close()
	e, err := engine.Open(filepath.Join(data, "refill.db"), w, model, speed, time.Now)
	if err != nil {
		return err
	}
	defer e.Close()
	e.Base = fmt.Sprintf("http://127.0.0.1:%d", port)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	code := 0
	if k, ok := model.(lang.Keeper); ok {
		go k.Tend(ctx)
		defer func() {
			if code == 0 { // not when starting over: it is needed again at once
				k.Release()
			}
		}()
	}
	dir := "voice"
	if os.Getenv("REFILL_VOICE") == "none" {
		dir = ""
	}
	arya := voice.New(dir)
	defer arya.Close()
	if arya.Ready() {
		go arya.Say("Hello.", "") // so that her first real words aren't late
	}
	s := &web.Server{Engine: e, Speed: speed, Voice: arya, Exit: func(c int) { code = c; cancel() }}
	h := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- h.Serve(ln) }()
	log.Printf("Refill is at http://127.0.0.1:%d", port)
	var wg sync.WaitGroup
	loop := func(step func() (bool, error)) {
		wg.Go(func() {
			for ctx.Err() == nil {
				did, err := step()
				wait := 100 * time.Millisecond
				if did {
					wait = 25 * time.Millisecond // so the eye can follow it
				}
				if err != nil && ctx.Err() == nil {
					log.Print(err)
					wait = time.Second
				}
				select {
				case <-time.After(wait):
				case <-ctx.Done():
				}
			}
		})
	}
	loop(e.Work)
	loop(func() (bool, error) { return e.Listen(ctx) })
	loop(func() (bool, error) { return e.ListenGroup(ctx) })
	parent := time.NewTicker(time.Second)
	defer parent.Stop()
	for err == nil && ctx.Err() == nil {
		select {
		case err = <-failed:
		case <-ctx.Done():
		case <-parent.C:
			if os.Getppid() == 1 {
				err = errors.New("the program that started this one has gone")
			}
		}
	}
	cancel()
	wg.Wait()
	h.Close()
	if code != 0 {
		arya.Close()
		e.Close()
		w.Close()
		os.Exit(code)
	}
	return err
}
