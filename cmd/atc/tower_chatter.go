package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/vsfg7/atc/pkg/controller"
)

// AI flights talking to the tower (operator 2026-12-30, for Germany: "just some
// theater while we are there waiting to take off"). The controller says what an
// AI flight is really doing (pkg/controller/ai_calls.go); this voices the
// flight and the tower's answer on the tower frequency.
//
// Real pilots come first: nothing starts unless the net has been quiet, and a
// pilot keying during the AI's call gets the frequency, not the tower's canned
// answer. A call that has waited too long is dropped, never said late. The
// lines carry no wind or numbers that change, so each is rendered once and kept
// on disk. A file tower_chatter.off beside atc.exe silences it.

var flagTowerChatter bool

const (
	towerChatterOffFile = "tower_chatter.off"
	towerChatterQuiet   = 8 * time.Second // net silent this long before an AI call
	towerChatterGap     = 6 * time.Second // between two AI exchanges
	towerChatterSoftDB  = 3.0             // a little under a normal transmission
)

// aiCallMaxAge: older than this the moment has passed.
var aiCallMaxAge = map[controller.AICallKind]time.Duration{
	controller.AITaxi:     45 * time.Second,
	controller.AIReady:    25 * time.Second,
	controller.AIAirborne: 40 * time.Second,
}

// towerChatterVoices are American men; a flight keeps the same one.
var towerChatterVoices = []string{elBrian, elEric, elRoger, elAdam, elHank}

// aiExchange is one AI call and the tower's answer, rendered.
type aiExchange struct {
	call                controller.AICall
	first, answer       string
	firstMP3, answerMP3 []byte
}

type towerChatterState struct {
	mu    sync.Mutex
	freq  float64
	names map[string]bool // SRS names our AI pilots have used
	heard time.Time       // last audio on the net that was not ours
	ended time.Time       // end of the last AI exchange
	onAir bool            // an AI pilot is speaking
}

var towerChatter = &towerChatterState{names: map[string]bool{}}

func srsSafeName(name string) string { return strings.ToUpper(strings.ReplaceAll(name, " ", "-")) }

func (t *towerChatterState) isName(srsName string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return srsName != "" && t.names[srsSafeName(srsName)]
}

// dropAudio is true for audio from one of our AI pilots; anything else counts
// as someone using the net. An origin with no name yet while an AI pilot is
// speaking is that pilot: its SRS client has only just joined.
func (t *towerChatterState) dropAudio(srsName string) bool {
	if t.ownPilot(srsName) {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if srsName != flagAirfield+"-ATC" { // our own reply coming back is nobody calling
		t.heard = time.Now()
	}
	return false
}

// isEcho is the last guard: a transcript that repeats a line we just sent.
func (t *towerChatterState) isEcho(text string) bool {
	t.mu.Lock()
	freq := t.freq
	t.mu.Unlock()
	return freq != 0 && isOwnEcho(freq, text)
}

// ownPilot is true for one of our AI pilots, or a client with no name yet while
// one is speaking.
func (t *towerChatterState) ownPilot(srsName string) bool {
	if t.isName(srsName) {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return srsName == "" && t.onAir
}

func (t *towerChatterState) setOnAir(name string, on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.onAir = on
	if on {
		t.names[srsSafeName(name)] = true
	}
}

func (t *towerChatterState) heardSince(at time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.heard.After(at)
}

// allowed is whether an AI call may start now.
func (t *towerChatterState) allowed(dir string, now time.Time) bool {
	if _, err := os.Stat(filepath.Join(dir, towerChatterOffFile)); err == nil {
		return false
	}
	return t.netQuiet(now)
}

// netQuiet: nobody has spoken for a moment, us included.
func (t *towerChatterState) netQuiet(now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return !ownTXOnAir(t.freq) && now.Sub(t.heard) >= towerChatterQuiet && now.Sub(t.ended) >= towerChatterGap
}

func flightHash(callsign string) int {
	flight, _, _ := strings.Cut(callsign, "-")
	h := fnv.New32a()
	h.Write([]byte(flight))
	return int(h.Sum32() % 1000)
}

func towerChatterVoice(callsign string) voiceProfile {
	return voiceProfile{voice: "echo", speed: 1.15, eleven: elevenVoice{
		ID: towerChatterVoices[flightHash(callsign)%len(towerChatterVoices)], Name: "AI pilot",
		Stability: 0.45, Style: 0.3, Speed: 1.15, Model: elFlash}}
}

// aiCallLines is what the flight says and what the tower answers. The wording
// varies by flight, not by chance, so the same mission reuses its clips.
func aiCallLines(c controller.AICall, tower string) (first, answer string) {
	rwy := spellRunwayWords(c.Runway)
	who := c.Spoken
	switch {
	case c.Size > 1 && c.Type != "":
		who += fmt.Sprintf(", flight of %s %ss", smallNumber(c.Size), c.Type)
	case c.Size > 1:
		who += ", flight of " + smallNumber(c.Size)
	case c.Type != "":
		who += ", single " + c.Type
	}
	alt := flightHash(c.Callsign)%2 == 1
	switch c.Kind {
	case controller.AITaxi:
		if alt {
			return fmt.Sprintf("%s, %s, ready to taxi.", tower, who),
				fmt.Sprintf("%s, %s, cleared to taxi runway %s, hold short and call ready.", c.Spoken, tower, rwy)
		}
		return fmt.Sprintf("%s, %s, request taxi.", tower, who),
			fmt.Sprintf("%s, %s, taxi to runway %s, hold short.", c.Spoken, tower, rwy)
	case controller.AIReady:
		first = fmt.Sprintf("%s, %s, holding short runway %s, ready for departure.", tower, c.Spoken, rwy)
		if alt {
			first = fmt.Sprintf("%s, %s, number one, runway %s, request takeoff.", tower, c.Spoken, rwy)
			if c.Follow {
				first = fmt.Sprintf("%s, %s, holding short runway %s, request takeoff.", tower, c.Spoken, rwy)
			}
		}
		if c.Follow {
			return first, fmt.Sprintf("%s, %s, follow the departing traffic, runway %s, cleared for takeoff.", c.Spoken, tower, rwy)
		}
		return first, fmt.Sprintf("%s, %s, runway %s, cleared for takeoff.", c.Spoken, tower, rwy)
	case controller.AIAirborne:
		if alt {
			return fmt.Sprintf("%s, %s, airborne, runway %s.", tower, c.Spoken, rwy),
				fmt.Sprintf("%s, %s, roger, frequency change approved, good day.", c.Spoken, tower)
		}
		return fmt.Sprintf("%s, %s is airborne.", tower, c.Spoken),
			fmt.Sprintf("%s, %s, copy airborne, switch approved.", c.Spoken, tower)
	}
	return "", ""
}

func smallNumber(n int) string {
	words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
	if n >= 0 && n < len(words) {
		return words[n]
	}
	return fmt.Sprint(n)
}

// aiCallFresh: the call still fits what the jet is doing.
func aiCallFresh(c controller.AICall, now time.Time, ctrl *controller.ATCController) bool {
	return now.Sub(c.At) <= aiCallMaxAge[c.Kind] && (c.Kind != controller.AIReady || ctrl.AIReadyStillOK(c.Callsign))
}

// nextAICall drops stale calls and picks the next one: a jet at the hold first
// (it is about to roll), then the oldest.
func nextAICall(pending []controller.AICall, now time.Time, ctrl *controller.ATCController) (next *controller.AICall, rest []controller.AICall) {
	pick := -1
	for _, c := range pending {
		if aiCallFresh(c, now, ctrl) {
			rest = append(rest, c)
			if pick < 0 || (c.Kind == controller.AIReady && rest[pick].Kind != controller.AIReady) {
				pick = len(rest) - 1
			}
		}
	}
	if pick < 0 {
		return nil, nil
	}
	c := rest[pick]
	return &c, append(rest[:pick:pick], rest[pick+1:]...)
}

// runTowerChatter watches the AI flights and queues their exchanges on txChan,
// so the tower's own replies and the theatre share one transmitter.
func runTowerChatter(ctx context.Context, apiKey, tower string, freqMHz float64, ctrl *controller.ATCController, txChan chan<- towerTX) {
	towerChatter.mu.Lock()
	towerChatter.freq = freqMHz
	towerChatter.mu.Unlock()
	log.Info().Float64("freq", freqMHz).Msg("Tower: AI flights on the radio")
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	var pending []controller.AICall
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		pending = append(pending, ctrl.PollAICalls(now)...)
		if len(pending) == 0 || len(txChan) > 0 || !towerChatter.allowed(installDir(), now) {
			continue
		}
		var call *controller.AICall
		if call, pending = nextAICall(pending, now, ctrl); call == nil {
			continue
		}
		x := aiExchange{call: *call}
		x.first, x.answer = aiCallLines(*call, tower)
		ttsCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		var err error
		x.firstMP3, err = synthesizeSpeechKept(ttsCtx, apiKey, x.first, towerChatterVoice(call.Callsign))
		if err == nil {
			x.answerMP3, err = synthesizeSpeechKept(ttsCtx, apiKey, x.answer, towerShiftProfile(currentTowerVoice(), time.Now()))
		}
		cancel()
		if err != nil {
			log.Warn().Err(err).Msg("AI pilot TTS failed")
			continue
		}
		// Rendering takes a moment: look again before queueing.
		if len(txChan) > 0 || !towerChatter.allowed(installDir(), time.Now()) || !aiCallFresh(*call, time.Now(), ctrl) {
			continue
		}
		done := make(chan struct{})
		select {
		case txChan <- towerTX{ai: &x, aiDone: done}:
		default:
			continue
		}
		select {
		case <-done:
		case <-ctx.Done():
			return
		}
	}
}

// playAIExchange is the transmitter's side: the AI pilot, then the tower,
// unless a real pilot has used the net since. mute sets the tower's receive
// cooldown for its own answer only, so a pilot can break in on the AI.
func playAIExchange(x *aiExchange, send func(mp3 []byte, name string), towerName string, mute func(text string)) {
	started := time.Now()
	log.Info().Str("flight", x.call.Callsign).Str("line", x.first).Msg("AI pilot on air")
	noteOwnTX(towerChatter.freq, x.first)
	towerChatter.setOnAir(x.call.Callsign, true)
	send(x.firstMP3, x.call.Callsign)
	towerChatter.setOnAir(x.call.Callsign, false)
	if towerChatter.heardSince(started) {
		log.Info().Str("flight", x.call.Callsign).Msg("AI exchange cut short — a pilot is on the net")
	} else {
		noteOwnTX(towerChatter.freq, x.answer)
		mute(x.answer)
		log.Info().Str("text", x.answer).Msg("Tower TX to AI flight")
		send(x.answerMP3, towerName)
	}
	towerChatter.mu.Lock()
	towerChatter.ended = time.Now()
	towerChatter.mu.Unlock()
}
