// Package voice turns Arya's words into speech on this machine. It runs a
// small Python helper, because that is what the voice model needs. Without the
// helper everything else still works, and the page uses the browser's voice.
package voice

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// Names are the voices offered, best first.
var Names = []string{"af_heart", "af_bella", "af_nicole", "bf_emma"}

// quiet is how long she waits before giving her memory back.
const quiet = 2 * time.Minute

var ErrNone = errors.New("Arya's voice isn't installed. Run voice/setup.sh")

type Voice struct {
	dir  string
	mu   sync.Mutex
	in   io.WriteCloser
	out  *bufio.Reader
	cmd  *exec.Cmd
	said map[string][]byte // the last few, as the page may ask again
	old  []string
	rest *time.Timer
}

func New(dir string) *Voice { return &Voice{dir: dir, said: map[string][]byte{}} }

func (v *Voice) python() string { return filepath.Join(v.dir, ".venv", "bin", "python") }

// Ready says whether the voice has been installed.
func (v *Voice) Ready() bool {
	if v.dir == "" {
		return false
	}
	for _, f := range []string{v.python(), filepath.Join(v.dir, "say.py"), filepath.Join(v.dir, "model", "kokoro-v1.0.onnx"), filepath.Join(v.dir, "model", "voices-v1.0.bin")} {
		if _, err := os.Stat(f); err != nil {
			return false
		}
	}
	return true
}

func (v *Voice) start() error {
	if v.cmd != nil {
		return nil
	}
	c := exec.Command(v.python(), filepath.Join(v.dir, "say.py"))
	c.Stderr = os.Stderr
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	v.cmd, v.in, v.out = c, in, bufio.NewReader(out)
	return nil
}

func (v *Voice) stop() {
	if v.cmd == nil {
		return
	}
	v.in.Close()
	v.cmd.Process.Kill()
	v.cmd.Wait()
	v.cmd = nil
}

func (v *Voice) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.stop()
}

// Say returns a WAV file. One at a time: she has one voice.
func (v *Voice) Say(text, name string) ([]byte, error) {
	if !v.Ready() {
		return nil, ErrNone
	}
	ok := false
	for _, n := range Names {
		ok = ok || n == name
	}
	if !ok {
		name = Names[0]
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.rest != nil {
		v.rest.Stop()
	}
	v.rest = time.AfterFunc(quiet, v.Close)
	key := name + "|" + text
	if b := v.said[key]; b != nil {
		return b, nil
	}
	b, err := v.ask(text, name)
	if err != nil { // the helper may have died: once more with a new one
		v.stop()
		if b, err = v.ask(text, name); err != nil {
			v.stop()
			return nil, err
		}
	}
	v.said[key] = b
	if v.old = append(v.old, key); len(v.old) > 20 {
		delete(v.said, v.old[0])
		v.old = v.old[1:]
	}
	return b, nil
}

func (v *Voice) ask(text, name string) ([]byte, error) {
	if err := v.start(); err != nil {
		return nil, err
	}
	// If it hangs, killing it ends the read below.
	p := v.cmd.Process
	late := time.AfterFunc(30*time.Second, func() { p.Kill() })
	defer late.Stop()
	if err := json.NewEncoder(v.in).Encode(map[string]any{"text": text, "voice": name, "speed": 0.95}); err != nil {
		return nil, err
	}
	var n uint32
	if err := binary.Read(v.out, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	if n == 0 || n > 50<<20 {
		return nil, errors.New("the voice made no sound")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(v.out, b)
	return b, err
}
