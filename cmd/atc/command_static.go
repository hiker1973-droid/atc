package main

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/rs/zerolog/log"
)

// Command's background static (operator 2026-12-02, listening sample 4): a
// recorded clip very quietly under every Command call, with the generated hiss
// turned down to make room for it. The clip is a local file beside atc.exe and
// is deliberately not in the repo (public, and the recording's licence is
// unknown). Without the file Command sounds as it did before.
const (
	commandStaticFile = "command_static.ogg"
	// commandStaticGainDB puts the clip about 24 dB under the processed voice.
	commandStaticGainDB = -13.3
	// commandStaticHissMul takes the medium tier's 0.030 hiss to 0.015.
	commandStaticHissMul = 0.5
	// commandStaticSpanSec is how far into the clip a call may start.
	commandStaticSpanSec = 110
)

// commandStaticPath is the clip to put under callsign's calls, or "" for none.
func commandStaticPath(callsign, dir string) string {
	if callsign == "" || callsign != flagCommandName {
		return ""
	}
	p := filepath.Join(dir, commandStaticFile)
	if fi, err := os.Stat(p); err != nil || fi.Size() == 0 {
		return ""
	}
	return p
}

// mixStatic writes voicePath with the clip under it, from a random point so
// calls do not all sound alike. The voice's length and level are unchanged.
func mixStatic(ffmpegPath, voicePath, clipPath, outPath string) error {
	cmd := exec.Command(ffmpegPath,
		"-y",
		"-i", voicePath,
		"-stream_loop", "-1",
		"-ss", strconv.Itoa(rand.Intn(commandStaticSpanSec)),
		"-i", clipPath,
		"-filter_complex", fmt.Sprintf(
			"[1:a]aformat=channel_layouts=mono,aresample=%d,volume=%.1fdB[bg];"+
				"[0:a][bg]amix=inputs=2:duration=first:normalize=0,alimiter=limit=0.95[out]",
			srsAudioRateHz, commandStaticGainDB),
		"-map", "[out]",
		"-c:a", "libmp3lame",
		"-ar", strconv.Itoa(srsAudioRateHz),
		"-b:a", "64k",
		outPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, string(out))
	}
	if fi, err := os.Stat(outPath); err != nil || fi.Size() == 0 {
		return fmt.Errorf("ffmpeg produced empty output")
	}
	return nil
}

// addCommandStatic puts the clip under a finished transmission. Any failure
// leaves the transmission as it was.
func addCommandStatic(path, callsign string, cleanup func()) (string, func()) {
	clip := commandStaticPath(callsign, installDir())
	if clip == "" {
		return path, cleanup
	}
	out := path + ".bg.mp3"
	if err := mixStatic(flagFFmpeg, path, clip, out); err != nil {
		os.Remove(out)
		log.Warn().Err(err).Str("callsign", callsign).Msg("background static failed — transmitting without it")
		return path, cleanup
	}
	return out, func() { os.Remove(out); cleanup() }
}
