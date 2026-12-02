package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCommandStaticPath(t *testing.T) {
	defer func(n string) { flagCommandName = n }(flagCommandName)
	flagCommandName = "vSFG-7-Command"
	dir := t.TempDir()
	if p := commandStaticPath(flagCommandName, dir); p != "" {
		t.Errorf("no clip file: got %q", p)
	}
	want := filepath.Join(dir, commandStaticFile)
	if err := os.WriteFile(want, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := commandStaticPath(flagCommandName, dir); p != want {
		t.Errorf("Command: got %q, want %q", p, want)
	}
	if p := commandStaticPath("OMDM-MSH", dir); p != "" {
		t.Errorf("other roles must not get the clip: got %q", p)
	}
}

// A real mix, so a bad filter string fails here and not on the air.
func TestMixStatic(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	dir := t.TempDir()
	voice, clip, out := filepath.Join(dir, "v.mp3"), filepath.Join(dir, "c.ogg"), filepath.Join(dir, "o.mp3")
	for path, args := range map[string][]string{
		voice: {"-f", "lavfi", "-i", "sine=f=440:d=3"},
		clip:  {"-f", "lavfi", "-i", "anoisesrc=d=5"},
	} {
		if o, err := exec.Command(ff, append(append([]string{"-y"}, args...), path)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, o)
		}
	}
	if err := mixStatic(ff, voice, clip, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	// The clip is shorter than the furthest start, so it must loop; the length stays the voice's.
	if d, err := mp3DurationSec(ff, b); err != nil || d < 2.8 || d > 3.4 {
		t.Errorf("length %.2f s (%v), want about 3", d, err)
	}
}
