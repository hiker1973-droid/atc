package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// Tanker altitude calls (operator 2026-12-12). The Caucasus Basic Training mission's
// F10 > Tankers menu moves a Texaco / Shell to a new altitude and writes one line to dcs.log:
//
//	[TankerAlt] CS=Texaco 2-1 MOVE ft=28000 from=24000 hold=30
//	[TankerAlt] CS=Texaco 2-1 RETURN ft=24000 from=28000 hold=30
//
// Each tanker net (cfg.Tacview == CS) says the call on its own frequency, in its own voice,
// the way Marshal picks up "TIW flag 320=N" (marshal_tiw.go). The mission also prints the
// same call as text, so a rig without this watcher still gets the message.
const tankerAltTick = 3 * time.Second

var tankerAltRe = regexp.MustCompile(`\[TankerAlt\] CS=(.+?) (MOVE|RETURN) ft=(\d+) from=(\d+) hold=(\d+)`)

type tankerAltCall struct {
	CS             string
	Kind           string // MOVE or RETURN
	Ft, From, Hold int
}

// tankerAltParse reads one dcs.log line.
func tankerAltParse(line string) (tankerAltCall, bool) {
	m := tankerAltRe.FindStringSubmatch(line)
	if m == nil {
		return tankerAltCall{}, false
	}
	ft, e1 := strconv.Atoi(m[3])
	from, e2 := strconv.Atoi(m[4])
	hold, e3 := strconv.Atoi(m[5])
	if e1 != nil || e2 != nil || e3 != nil {
		return tankerAltCall{}, false
	}
	return tankerAltCall{CS: m[1], Kind: m[2], Ft: ft, From: from, Hold: hold}, true
}

// tankerAltText is what the tanker says. Altitudes are angels, read digit by digit like the rest of the net.
func tankerAltText(c tankerAltCall, spoken string, boom bool) string {
	angels := func(ft int) string { return spokenDigits((ft + 500) / 1000) }
	if c.Kind == "RETURN" {
		return fmt.Sprintf("Receivers, %s, returning to angels %s.", spoken, angels(c.Ft))
	}
	hold := "basket"
	if boom {
		hold = "boom"
	}
	text := fmt.Sprintf("Receivers, %s, moving to angels %s for a smoother ride. Expect a turn, stay clear of the %s until the track settles.",
		spoken, angels(c.Ft), hold)
	if c.Hold > 0 && c.From > 0 {
		text += fmt.Sprintf(" Back to angels %s in %s minutes.", angels(c.From), minutesSpoken(c.Hold))
	}
	return text
}

func minutesSpoken(n int) string {
	if n == 30 {
		return "thirty"
	}
	return strconv.Itoa(n)
}

// tankerAltTail returns the calls in new lines since off, and the new offset (whole lines only; a shrunk file is read from 0).
func tankerAltTail(path string, off int64) ([]tankerAltCall, int64) {
	f, err := os.Open(path)
	if err != nil {
		return nil, off
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, off
	}
	if st.Size() < off {
		off = 0
	}
	if st.Size() == off {
		return nil, off
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, off
	}
	buf, err := io.ReadAll(f)
	if err != nil {
		return nil, off
	}
	end := len(buf)
	for end > 0 && buf[end-1] != '\n' {
		end--
	}
	var out []tankerAltCall
	for _, line := range strings.Split(string(buf[:end]), "\n") {
		if c, ok := tankerAltParse(line); ok {
			out = append(out, c)
		}
	}
	return out, off + int64(end)
}

// watchTankerAlt speaks the altitude calls for one tanker net.
func watchTankerAlt(ctx context.Context, apiKey string, cfg tankerConfig) {
	path := tiwLogPath()
	if path == "" {
		log.Info().Str("tanker", cfg.Tacview).Msg("Tanker: no dcs.log found, altitude calls off")
		return
	}
	var off int64
	if st, err := os.Stat(path); err == nil {
		off = st.Size() // history is not replayed
	}
	log.Info().Str("log", path).Str("tanker", cfg.Tacview).Msg("Tanker: watching dcs.log for altitude moves")
	tk := time.NewTicker(tankerAltTick)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
		var calls []tankerAltCall
		calls, off = tankerAltTail(path, off)
		for _, c := range calls {
			if !strings.EqualFold(c.CS, cfg.Tacview) {
				continue
			}
			text := tankerAltText(c, cfg.Spoken, cfg.Boom)
			log.Info().Str("tanker", cfg.Tacview).Str("kind", c.Kind).Int("ft", c.Ft).Str("text", text).Msg("Tanker altitude call")
			noteOwnTX(cfg.FreqMHz, text)
			mp3, err := synthesizeSpeech(ctx, apiKey, text, cfg.Voice)
			if err != nil {
				log.Error().Err(err).Msg("Tanker altitude call TTS failed")
				continue
			}
			srsHost, srsPort, _ := net.SplitHostPort(flagSRSAddr)
			transmitExternalAudioFile(ctx, mp3, cfg.FreqMHz, cfg.Name, srsHost, srsPort, flagExternalAudio)
		}
	}
}
