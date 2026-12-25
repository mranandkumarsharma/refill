package voice

import (
	"os"
	"path/filepath"
	"testing"
)

// helper stands in for Python: a shell script that answers in the same way.
func helper(t *testing.T, script string) *Voice {
	dir := t.TempDir()
	for f, text := range map[string]string{".venv/bin/python": "#!/bin/sh\n" + script, "say.py": "", "model/kokoro-v1.0.onnx": "", "model/voices-v1.0.bin": ""} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	v := New(dir)
	t.Cleanup(v.Close)
	return v
}

func TestSay(t *testing.T) {
	v := helper(t, `while read -r l; do printf '\003\000\000\000abc'; done`)
	for _, text := range []string{"one", "two", "one"} {
		if b, err := v.Say(text, "af_heart"); err != nil || string(b) != "abc" {
			t.Fatalf("%s: %q %v", text, b, err)
		}
	}
}

func TestTheHelperDies(t *testing.T) {
	v := helper(t, `read -r l; printf '\003\000\000\000abc'`) // one answer, and gone
	for _, text := range []string{"one", "two", "three"} {
		if b, err := v.Say(text, "no such voice"); err != nil || string(b) != "abc" {
			t.Fatalf("%s: %q %v", text, b, err)
		}
	}
}

func TestNoSound(t *testing.T) {
	if _, err := helper(t, `while read -r l; do printf '\000\000\000\000'; done`).Say("one", ""); err == nil {
		t.Error("silence was taken for speech")
	}
	if _, err := New(t.TempDir()).Say("one", ""); err != ErrNone {
		t.Errorf("not installed: %v", err)
	}
}
