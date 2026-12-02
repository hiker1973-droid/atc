package main

import (
	"context"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

// Fake radio traffic on Command, for realism (operator 2026-12-02: "fake radio
// traffic from other flights", seven made-up callsigns). Every few minutes one
// flight makes a routine call and Command answers. Only with a player in an
// aircraft on SRS and the net quiet. Routine traffic only: nothing a pilot
// might act on. A file command_chatter.off beside atc.exe silences it.

var flagCommandChatter bool

const (
	chatterOffFile   = "command_chatter.off"
	chatterMinGap    = 4 * time.Minute
	chatterMaxGap    = 10 * time.Minute
	chatterQuiet     = 30 * time.Second // net silent this long before a call
	chatterRetry     = 20 * time.Second // when it is not
	chatterQuieterDB = 8.0              // under a normal transmission: they sound distant
)

// chatterFlight is one made-up flight: its spoken name and its pilot's voice.
type chatterFlight struct {
	name, spoken, voiceID string
}

var chatterFlights = []chatterFlight{
	{"Halo 1-1", "Halo one one", elCharlie},
	{"Ice 2-1", "Ice two one", elDaniel},
	{"Mako 3-1", "Mako three one", elEric},
	{"Anvil 1-1", "Anvil one one", elBrian},
	{"Bruiser 4-1", "Bruiser four one", elAdam},
	{"Sting 2-1", "Sting two one", elGeorge},
	{"Gypsy 5-1", "Gypsy five one", elLily},
}

// chatterExchanges: the flight's words and Command's, {cs} = the flight. Each
// belongs to one flight (chatterFlightFor), so a line is rendered once, not
// once per flight: all seven saying all of them costs seven times the credits.
var chatterExchanges = [][2]string{
	{"Command, {cs}, airborne, proceeding to station.", "{cs}, Command, copy, airborne."},
	{"Command, {cs}, on station.", "{cs}, Command, copy, on station."},
	{"Command, {cs}, off station, returning to base.", "{cs}, Command, copy, returning to base."},
	{"Command, {cs}, tanker complete, proceeding back to station.", "{cs}, Command, copy."},
	{"Command, {cs}, comm check.", "{cs}, Command, loud and clear."},
	{"Command, {cs}, operations normal.", "{cs}, Command, roger."},
	{"Command, {cs}, holding as fragged.", "{cs}, Command, copy, holding."},
	{"Command, {cs}, mission complete, request to switch tower.", "{cs}, Command, switch approved, good day."},
	{"Command, {cs}, radio check on button three.", "{cs}, Command, loud and clear."},
	{"Command, {cs}, checking in, two ship, as fragged.", "{cs}, Command, copy, two ship."},
	{"Command, {cs}, departing the field, climbing.", "{cs}, Command, copy, report on station."},
	{"Command, {cs}, level at assigned altitude.", "{cs}, Command, roger, level."},
	{"Command, {cs}, proceeding to the tanker.", "{cs}, Command, copy, proceeding to tanker."},
	{"Command, {cs}, established on the tanker track.", "{cs}, Command, copy, call when complete."},
	{"Command, {cs}, fuel state is good, continuing.", "{cs}, Command, roger, continue."},
	{"Command, {cs}, request ten more minutes on station.", "{cs}, Command, approved, ten minutes."},
	{"Command, {cs}, words for us?", "{cs}, Command, negative, no change to your tasking."},
	{"Command, {cs}, systems check complete, all green.", "{cs}, Command, copy, all green."},
	{"Command, {cs}, weather at altitude is clear, good visibility.", "{cs}, Command, copy the weather, thanks."},
	{"Command, {cs}, light chop in the climb, nothing significant.", "{cs}, Command, roger, light chop."},
	{"Command, {cs}, rejoined, flight is complete.", "{cs}, Command, copy, flight complete."},
	{"Command, {cs}, request to switch frequencies, back in five.", "{cs}, Command, approved, report back up."},
	{"Command, {cs}, back on your frequency.", "{cs}, Command, welcome back."},
}

// chatterFlightFor is the flight that says exchange k.
func chatterFlightFor(k int) chatterFlight { return chatterFlights[k%len(chatterFlights)] }

// pickChatter is a random exchange from a flight other than the one that said
// last (-1: none yet).
func pickChatter(last int) int {
	for {
		k := rand.Intn(len(chatterExchanges))
		if last < 0 || chatterFlightFor(k).name != chatterFlightFor(last).name {
			return k
		}
	}
}

// isChatterCall is true for a made-up flight's SRS name ("Halo-1-1").
func isChatterCall(srsName string) bool {
	for _, f := range chatterFlights {
		if strings.EqualFold(strings.ReplaceAll(srsName, " ", "-"), strings.ReplaceAll(f.name, " ", "-")) {
			return true
		}
	}
	return false
}

// chatterNet is what the chatter needs to know about the Command net.
type chatterNet struct {
	mu      sync.Mutex
	heard   time.Time       // last audio that was not a made-up flight's
	players map[string]bool // SRS clients in an aircraft
}

var commandNet = &chatterNet{players: map[string]bool{}}

func (n *chatterNet) noteAudio(srsName string) {
	if isChatterCall(srsName) {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.heard = time.Now()
}

func (n *chatterNet) lastHeard() time.Time {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.heard
}

// aircraftPrefixes starts the SRS unit name of a player in a jet or helicopter.
var aircraftPrefixes = []string{"FA-18", "F-16", "F-14", "F-15", "F-4", "F-5", "A-10", "AV8", "AH-64", "UH-1", "CH-47", "OH-58", "Ka-50", "Mi-", "JF-17", "M-2000", "Mirage", "AJS37", "MiG-", "Su-", "C-101", "L-39", "T-45"}

func inAircraft(unit string) bool {
	for _, p := range aircraftPrefixes {
		if len(unit) >= len(p) && strings.EqualFold(unit[:len(p)], p) {
			return true
		}
	}
	return false
}

// note reads one SRS server message: a sync (2) lists every client, an update
// carries one, and 5 is a client leaving.
func (n *chatterNet) note(line []byte) {
	var msg struct {
		MsgType int
		Client  *srsClient
		Clients []srsClient
	}
	if json.Unmarshal(line, &msg) != nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if msg.MsgType == 2 {
		n.players = map[string]bool{}
	}
	set := func(c srsClient) {
		if c.ClientGuid == "" || c.RadioInfo == nil {
			return
		}
		if inAircraft(c.RadioInfo.Unit) {
			n.players[c.ClientGuid] = true
		} else {
			delete(n.players, c.ClientGuid)
		}
	}
	if msg.Client != nil {
		if msg.MsgType == 5 {
			delete(n.players, msg.Client.ClientGuid)
			return
		}
		set(*msg.Client)
	}
	for _, c := range msg.Clients {
		set(c)
	}
}

func (n *chatterNet) playerCount() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.players)
}

// chatterAllowed is whether a made-up call may start now.
func chatterAllowed(n *chatterNet, freqMHz float64, dir string, now time.Time) bool {
	if _, err := os.Stat(filepath.Join(dir, chatterOffFile)); err == nil {
		return false
	}
	return n.playerCount() > 0 && !ownTXOnAir(freqMHz) && now.Sub(n.lastHeard()) >= chatterQuiet
}

func chatterVoice(f chatterFlight) voiceProfile {
	return voiceProfile{voice: "echo", speed: 1.15, eleven: elevenVoice{
		ID: f.voiceID, Name: "Chatter", Stability: 0.45, Style: 0.3, Speed: 1.15, Model: elFlash}}
}

func chatterLines(f chatterFlight, e [2]string) (call, reply string) {
	return strings.ReplaceAll(e[0], "{cs}", f.spoken), strings.ReplaceAll(e[1], "{cs}", f.spoken)
}

// runCommandChatter transmits until ctx ends. The lines are fixed, so each is
// rendered once and kept on disk (tts_disk.go).
func runCommandChatter(ctx context.Context, apiKey string, freqMHz float64, channelName string, command voiceProfile, srsHost, srsPort, externalAudioPath string) {
	log.Info().Float64("freq", freqMHz).Msg("Command: fake radio traffic on")
	wait := chatterMinGap
	last := -1
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if !chatterAllowed(commandNet, freqMHz, installDir(), time.Now()) {
			wait = chatterRetry
			continue
		}
		wait = chatterMinGap + time.Duration(rand.Int63n(int64(chatterMaxGap-chatterMinGap)))
		last = pickChatter(last)
		f := chatterFlightFor(last)
		call, reply := chatterLines(f, chatterExchanges[last])
		callMP3, err := synthesizeSpeechKept(ctx, apiKey, call, chatterVoice(f))
		if err != nil {
			log.Warn().Err(err).Msg("Chatter TTS failed")
			continue
		}
		replyMP3, err := synthesizeSpeechKept(ctx, apiKey, reply, command)
		if err != nil {
			log.Warn().Err(err).Msg("Chatter TTS failed")
			continue
		}
		// Speech takes a moment to render: look again before keying.
		if !chatterAllowed(commandNet, freqMHz, installDir(), time.Now()) {
			continue
		}
		started := time.Now()
		log.Info().Str("flight", f.name).Str("line", call).Msg("Chatter on air")
		noteOwnTX(freqMHz, call)
		transmitExternalAudioFile(ctx, callMP3, freqMHz, f.name, srsHost, srsPort, externalAudioPath)
		// A real pilot keyed up meanwhile: leave the net to them.
		if commandNet.lastHeard().After(started) {
			continue
		}
		noteOwnTX(freqMHz, reply)
		transmitExternalAudioFile(ctx, replyMP3, freqMHz, channelName, srsHost, srsPort, externalAudioPath)
	}
}
