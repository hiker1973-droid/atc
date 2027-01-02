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

	"github.com/vsfg7/atc/pkg/composer"
	"github.com/vsfg7/atc/pkg/controller"
	"github.com/vsfg7/atc/pkg/miz"
)

// AI flights talking to the tower (operator 2026-12-30, for Germany: "just some
// theater while we are there waiting to take off"). The controller says what an
// AI flight is really doing (pkg/controller/ai_calls.go); this voices the
// flight and the tower's answer on the tower frequency.
//
// Real pilots come first: nothing starts unless the net has been quiet, and a
// pilot keying during the AI's call gets the frequency, not the tower's canned
// answer. A call that has waited too long is dropped, never said late. Wind and
// altimeter are the mission's and the wording is fixed per flight, so each line
// is rendered once per weather and kept on disk. A file tower_chatter.off beside atc.exe silences it.

var flagTowerChatter bool

const (
	towerChatterOffFile = "tower_chatter.off"
	towerChatterQuiet   = 8 * time.Second // net silent this long before an AI call
	towerChatterGap     = 6 * time.Second // between two AI exchanges
	towerChatterSoftDB  = 3.0             // a little under a normal transmission
)

// aiCallMaxAge: older than this the moment has passed.
var aiCallMaxAge = map[controller.AICallKind]time.Duration{
	controller.AIStartup:  60 * time.Second,
	controller.AITaxi:     45 * time.Second,
	controller.AIReady:    25 * time.Second,
	controller.AIAirborne: 60 * time.Second,
	controller.AIClear:    60 * time.Second,
	controller.AIHandoff:  40 * time.Second,
}

// aiCallRank: a jet at the hold is about to roll and one just airborne needs its
// heading, so those come first, the one nearest its time limit before the other.
// A parked one can wait.
var aiCallRank = map[controller.AICallKind]int{controller.AIReady: 0, controller.AIStartup: 2, controller.AITaxi: 1,
	controller.AIAirborne: 0, controller.AIClear: 0, controller.AIHandoff: 1}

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

// realPilot is true for a named client that is none of ours. The tower mutes
// its receiver while it speaks and about 5 s beyond, so as not to hear itself.
// With AI flights to answer it is often speaking: Ramstein 2026-12-31 13:00:13,
// Raider 302's taxi call came during that and only "Request taxi." got through.
// Our own audio always comes from a "-ATC" client, an AI pilot, or one so new
// that it has no name yet; those stay muted.
func (t *towerChatterState) realPilot(srsName string) bool {
	return srsName != "" && !strings.HasSuffix(srsName, "-ATC") && !t.isName(srsName)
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
	n := flightHash(callsign)
	if _, jet, ok := strings.Cut(callsign, "-"); ok && jet != "1" {
		n++ // a wingman is another man
	}
	return voiceProfile{voice: "echo", speed: 1.15, eleven: elevenVoice{
		ID: towerChatterVoices[n%len(towerChatterVoices)], Name: "AI pilot",
		Stability: 0.45, Style: 0.3, Speed: 1.15, Model: elFlash}}
}

// aiCallLines is what the flight says and what the tower answers. The wording
// varies by flight, not by chance, so the same mission reuses its clips.
// It is the sequence a player gets (composer.go): the same calls, answers and
// departure angels. first is empty for the tower's own handoff call.
func aiCallLines(c controller.AICall, tower string, wx aiWeather) (first, answer string) {
	rwy := spellRunwayWords(c.Runway)
	field := strings.TrimSuffix(tower, " Tower")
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
	case controller.AIStartup:
		first = fmt.Sprintf("%s Ground, %s, request startup.", field, who)
		if alt {
			return first, fmt.Sprintf("%s, %s Ground, startup approved, altimeter %s, advise ready to taxi.", c.Spoken, field, wx.altimeter)
		}
		return first, fmt.Sprintf("%s, %s Ground, startup approved.", c.Spoken, field)
	case controller.AIHandoff:
		dest := "frequency change approved"
		if wx.handoff != "" {
			dest = "contact " + wx.handoff
		}
		return "", fmt.Sprintf("%s, %s Departure, %s miles, angels %s, leaving my airspace, %s. Good day.",
			c.Spoken, field, smallNumber(c.DistNm), smallNumber(c.Angels), dest)
	case controller.AITaxi:
		if alt {
			return fmt.Sprintf("%s, %s, ready to taxi.", tower, who),
				fmt.Sprintf("%s, %s, altimeter %s, cleared to taxi runway %s, hold short and call ready.", c.Spoken, tower, wx.altimeter, rwy)
		}
		return fmt.Sprintf("%s, %s, request taxi.", tower, who),
			fmt.Sprintf("%s, %s, taxi to runway %s, altimeter %s, hold short, advise ready.", c.Spoken, tower, rwy, wx.altimeter)
	case controller.AIReady:
		first = fmt.Sprintf("%s, %s, holding short runway %s.", tower, c.Spoken, rwy)
		if c.LinedUp {
			first = fmt.Sprintf("%s, %s, lined up runway %s, ready for departure.", tower, c.Spoken, rwy)
		}
		follow := ""
		if c.Follow {
			follow = "follow the departing traffic, "
		}
		if c.Wake != "" {
			follow = c.Wake + ", " + follow
		}
		if alt {
			return first, fmt.Sprintf("%s, %s, %srunway %s, wind %s, cleared for departure, report airborne when clear.", c.Spoken, tower, follow, rwy, wx.wind)
		}
		return first, fmt.Sprintf("%s, %s, %swind %s, runway %s, cleared for takeoff. Report airborne when clear.", c.Spoken, tower, follow, wx.wind, rwy)
	case controller.AIAirborne:
		first = fmt.Sprintf("%s, %s, airborne, clear active %s.", tower, c.Spoken, rwy)
		if !c.Clear {
			first = fmt.Sprintf("%s, %s, airborne.", tower, c.Spoken) // the last wingman will call it clear
		}
		flight := c.Spoken
		if c.Size > 1 {
			flight += " flight"
		}
		turn := composer.SpokenTurn(c.Heading, c.Runway)
		if turn != "" {
			turn += ", "
		}
		verb := "climb to angels"
		if alt {
			verb = "proceed to angels"
		}
		return first, fmt.Sprintf("%s, %s, %s%s %s, expect handoff at %s miles.", flight, tower, turn, verb, smallNumber(c.Angels), smallNumber(c.DistNm))
	case controller.AIClear:
		return fmt.Sprintf("%s, %s, airborne, clear active %s.", tower, c.Spoken, rwy),
			fmt.Sprintf("%s, %s, roger.", c.Spoken, tower)
	}
	return "", ""
}

// aiWeather is what the tower's answers need besides the call itself.
type aiWeather struct{ wind, altimeter, handoff string }

// loadAIRoutes gives the tower the first leg of every AI jet in the mission.
func loadAIRoutes(ctrl *controller.ATCController, mizPath string) {
	if !flagTowerChatter {
		return
	}
	d, err := miz.ReadDepartures(mizPath)
	if err != nil {
		log.Warn().Err(err).Msg("AI departure headings not available from this mission")
	}
	r := make(map[string]controller.AIRoute, len(d))
	for name, x := range d {
		r[name] = controller.AIRoute{To: x.To, AltFt: x.AltFt}
	}
	ctrl.SetAIRoutes(r)
	log.Info().Int("aircraft", len(r)).Str("miz", filepath.Base(mizPath)).Msg("AI departure headings read from the mission")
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
	return now.Sub(c.At) <= aiCallMaxAge[c.Kind] &&
		(c.Kind != controller.AIReady || ctrl.AIReadyStillOK(c.Callsign)) &&
		(c.Kind != controller.AIStartup || ctrl.AIStillParked(c.Callsign))
}

// nextAICall drops stale calls and picks the next one: a jet at the hold first
// or one just airborne, then the oldest.
func nextAICall(pending []controller.AICall, now time.Time, ctrl *controller.ATCController) (next *controller.AICall, rest []controller.AICall) {
	pick := -1
	for _, c := range pending {
		if aiCallFresh(c, now, ctrl) {
			rest = append(rest, c)
			if pick < 0 {
				pick = 0
				continue
			}
			p := rest[pick]
			r, pr := aiCallRank[c.Kind], aiCallRank[p.Kind]
			if r < pr || r == 0 && pr == 0 && c.At.Add(aiCallMaxAge[c.Kind]).Before(p.At.Add(aiCallMaxAge[p.Kind])) {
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

// aiAnswerVoice: Ground, Tower and Departure sound as they do for a player.
func aiAnswerVoice(kind controller.AICallKind) voiceProfile {
	switch kind {
	case controller.AIStartup:
		return groundProfile(currentTowerVoice())
	case controller.AIHandoff:
		return departureProfile(currentTowerVoice())
	}
	return towerShiftProfile(currentTowerVoice(), time.Now())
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
		var wx aiWeather
		wx.wind, wx.altimeter, wx.handoff = ctrl.AIWeather()
		x.first, x.answer = aiCallLines(*call, tower, wx)
		ttsCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		var err error
		if x.first != "" {
			x.firstMP3, err = synthesizeSpeechKept(ttsCtx, apiKey, x.first, towerChatterVoice(call.Callsign))
		}
		if err == nil {
			x.answerMP3, err = synthesizeSpeechKept(ttsCtx, apiKey, x.answer, aiAnswerVoice(call.Kind))
		}
		cancel()
		if err != nil {
			log.Warn().Err(err).Msg("AI pilot TTS failed")
			pending = append(pending, *call)
			continue
		}
		// Rendering takes a moment: look again before queueing. A net that got
		// busy meanwhile only delays the call; it used to be lost (Hawg 3-2's
		// "clear active", Bodo 2027-01-01). One that is stale goes at the next pick.
		if len(txChan) > 0 || !towerChatter.allowed(installDir(), time.Now()) || !aiCallFresh(*call, time.Now(), ctrl) {
			pending = append(pending, *call)
			continue
		}
		done := make(chan struct{})
		select {
		case txChan <- towerTX{ai: &x, aiDone: done}:
		default:
			pending = append(pending, *call)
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
	if x.first != "" {
		log.Info().Str("flight", x.call.Callsign).Str("line", x.first).Msg("AI pilot on air")
		noteOwnPilotTX(towerChatter.freq, x.first, x.call.Callsign)
		towerChatter.setOnAir(x.call.Callsign, true)
		send(x.firstMP3, x.call.Callsign)
		towerChatter.setOnAir(x.call.Callsign, false)
	}
	if towerChatter.heardSince(started) {
		log.Info().Str("flight", x.call.Callsign).Msg("AI exchange cut short — a pilot is on the net")
	} else {
		noteOwnPilotTX(towerChatter.freq, x.answer, x.call.Callsign)
		mute(x.answer)
		log.Info().Str("text", x.answer).Msg("Tower TX to AI flight")
		send(x.answerMP3, towerName)
	}
	towerChatter.mu.Lock()
	towerChatter.ended = time.Now()
	towerChatter.mu.Unlock()
}
