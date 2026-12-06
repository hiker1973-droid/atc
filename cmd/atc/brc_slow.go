package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// brcSlowTempo: the spoken BRC digits are played 20% slower (operator
// 2026-11-22, "slow it down when they say BRC by 20%"). ElevenLabs' speed
// setting is not linear, so the BRC is rendered as its own clip and stretched
// on the audio (ffmpeg atempo, pitch kept), as Hitman's line 6 is.
const brcSlowTempo = 0.80

// brcCallRe is "BRC zero... nine... six" as brcSpeech writes it.
var brcCallRe = regexp.MustCompile(`(?i)\bBRC (?:zero|one|two|three|four|five|six|seven|eight|nine)(?:\.{3} ?(?:zero|one|two|three|four|five|six|seven|eight|nine))+`)

// splitBRC cuts text around its first spoken BRC; ok is false when it has none.
func splitBRC(text string) (pre, brc, post string, ok bool) {
	loc := brcCallRe.FindStringIndex(text)
	if loc == nil {
		return text, "", "", false
	}
	return strings.TrimSpace(text[:loc[0]]), text[loc[0]:loc[1]], strings.TrimSpace(text[loc[1]:]), true
}

// brcSegmentText tidies the pieces around the BRC before they are rendered
// on their own. The text after the digits begins with the punctuation that
// followed them (", altimeter ..." or a lone "."); rendered alone, a stray "."
// is a breath or a mumble after the BRC (the stutter operator heard on the
// Marshal BRC call 2026-12-05) and a leading "," makes the clip start
// hesitantly. Leading punctuation goes; a post with nothing to say is dropped
// and the BRC clip keeps its full stop.
func brcSegmentText(pre, brc, post string) (string, string, string) {
	post = strings.TrimSpace(strings.TrimLeft(post, " ,;:.…-"))
	if !strings.ContainsAny(post, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") {
		post = ""
	}
	if post == "" {
		brc += "."
	}
	return pre, brc, post
}

// speakWithSlowBRC speaks text with vp, the BRC digits 20% slower. Each piece
// is rendered on its own, then all of them are joined in ONE ffmpeg pass:
// edge silence trimmed, the BRC stretched in the graph, a short gap between,
// one MP3 encode (it used to be three encodes with an 80 ms gap each, and the
// seams were audible). Any failure of the split path falls back to the whole
// line at the normal speed.
func speakWithSlowBRC(ctx context.Context, apiKey, text string, vp voiceProfile) ([]byte, error) {
	pre, brc, post, ok := splitBRC(text)
	if !ok {
		return synthesizeSpeech(ctx, apiKey, text, vp)
	}
	pre, brc, post = brcSegmentText(pre, brc, post)
	var clips [][]byte
	var tempos []float64
	for _, seg := range []string{pre, brc, post} {
		if seg == "" {
			continue
		}
		segVP := vp
		tempo := 1.0
		if seg == brc {
			segVP.eleven.Tempo = 0 // the BRC keeps its own pace (Deckboss Tempo 1.10 is for the rest of the line)
			tempo = brcSlowTempo
		}
		clip, err := synthesizeSpeech(ctx, apiKey, seg, segVP)
		if err != nil {
			log.Warn().Err(err).Msg("BRC split TTS failed - speaking whole line at normal speed")
			return synthesizeSpeech(ctx, apiKey, text, vp)
		}
		clips = append(clips, clip)
		tempos = append(tempos, tempo)
	}
	joined, err := joinSpeechClips(clips, tempos, flagFFmpeg, brcJoinGapSec)
	if err != nil {
		log.Warn().Err(err).Msg("BRC join failed - speaking whole line at normal speed")
		return synthesizeSpeech(ctx, apiKey, text, vp)
	}
	return joined, nil
}

// brcJoinGapSec is the silence between the pieces of a BRC line, after each
// piece's own edge silence has been trimmed.
const brcJoinGapSec = 0.06

// brcJoinFilter builds the single-pass graph: each clip to the SRS rate, mono,
// stretched if asked, the silence trimmed from both ends, then joined with a
// short gap.
func brcJoinFilter(tempos []float64, gapSec float64) string {
	trim := "silenceremove=start_periods=1:start_threshold=-50dB:start_silence=0.01"
	var b strings.Builder
	var labels strings.Builder
	for i, tempo := range tempos {
		fmt.Fprintf(&b, "[%d:a]aresample=%d,aformat=channel_layouts=mono", i, srsAudioRateHz)
		if tempo != 1.0 {
			fmt.Fprintf(&b, ",atempo=%.4f", tempo)
		}
		fmt.Fprintf(&b, ",%s,areverse,%s,areverse[c%d];", trim, trim, i)
		if i > 0 {
			fmt.Fprintf(&b, "anullsrc=r=%d:cl=mono,atrim=duration=%.3f[g%d];", srsAudioRateHz, gapSec, i)
			fmt.Fprintf(&labels, "[g%d]", i)
		}
		fmt.Fprintf(&labels, "[c%d]", i)
	}
	fmt.Fprintf(&b, "%sconcat=n=%d:v=0:a=1[out]", labels.String(), 2*len(tempos)-1)
	return b.String()
}

// joinSpeechClips joins MP3 clips in one ffmpeg pass (see brcJoinFilter).
func joinSpeechClips(clips [][]byte, tempos []float64, ffmpegPath string, gapSec float64) ([]byte, error) {
	if len(clips) == 0 || len(clips) != len(tempos) {
		return nil, fmt.Errorf("no clips to join")
	}
	if len(clips) == 1 && tempos[0] == 1.0 {
		return clips[0], nil
	}
	args := []string{"-y"}
	for _, c := range clips {
		f, err := os.CreateTemp("", "atc-brc-in-*.mp3")
		if err != nil {
			return nil, err
		}
		defer os.Remove(f.Name())
		if _, err := f.Write(c); err != nil {
			f.Close()
			return nil, err
		}
		f.Close()
		args = append(args, "-i", f.Name())
	}
	outPath := filepath.Join(os.TempDir(), fmt.Sprintf("atc-brc-out-%d.mp3", time.Now().UnixNano()))
	defer os.Remove(outPath)
	args = append(args, "-filter_complex", brcJoinFilter(tempos, gapSec), "-map", "[out]",
		"-c:a", "libmp3lame", "-ar", strconv.Itoa(srsAudioRateHz), "-b:a", "64k", outPath)
	if out, err := exec.Command(ffmpegPath, args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, string(out))
	}
	data, err := os.ReadFile(outPath)
	if err != nil || len(data) == 0 {
		return nil, fmt.Errorf("ffmpeg produced empty output")
	}
	return data, nil
}
