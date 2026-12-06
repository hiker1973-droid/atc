package main

import (
	"os/exec"
	"testing"
)

// The single-pass join runs, stretches the BRC and keeps all three pieces.
func TestJoinSpeechClips(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	tone := func(sec string) []byte {
		out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "sine=f=300:d="+sec, "-f", "mp3", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	got, err := joinSpeechClips([][]byte{tone("1"), tone("1"), tone("1")}, []float64{1, brcSlowTempo, 1}, ff, brcJoinGapSec)
	if err != nil || len(got) < 1000 {
		t.Fatalf("join: %v, %d bytes", err, len(got))
	}
}
