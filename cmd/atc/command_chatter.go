package main

import (
	"context"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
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

// chatterExchange is one call and its answer, {cs} = the flight, {field} = the
// theatre's nearest field. Each belongs to one flight, so a line is rendered
// once, not once per flight (seven times the credits). commandFirst: Command
// makes the call (troops in contact) and the flight answers.
type chatterExchange struct {
	flight        int // index into chatterFlights
	first, answer string
	commandFirst  bool
}

// The operator's lines (2026-12-05).
var chatterExchanges = []chatterExchange{
	{0, "Command, {cs}, airborne, proceeding to station.", "{cs}, Command, copy, airborne.", false},
	{1, "Command, {cs}, on station.", "{cs}, Command, copy, on station.", false},
	{2, "Command, {cs}, off station, returning to base.", "{cs}, Command, copy, returning to base.", false},
	{3, "Command, {cs}, tanker complete, proceeding back to station.", "{cs}, Command, copy.", false},
	{4, "Command, {cs}, comm check.", "{cs}, Command, loud and clear.", false},
	{5, "Command, {cs}, operations normal.", "{cs}, Command, roger.", false},
	{6, "Command, {cs}, holding as fragged.", "{cs}, Command, copy, holding.", false},
	{0, "Command, {cs}, mission complete, request to switch tower.", "{cs}, Command, switch approved, good day.", false},
	{1, "Command, {cs}, radio check on button three.", "{cs}, Command, loud and clear.", false},
	{2, "Command, {cs}, checking in, two ship, as fragged.", "{cs}, Command, copy, two ship.", false},
	{3, "Command, {cs}, departing the field, climbing.", "{cs}, Command, copy, report on station.", false},
	{4, "Command, {cs}, level at assigned altitude.", "{cs}, Command, roger, level.", false},
	{5, "Command, {cs}, proceeding to the tanker.", "{cs}, Command, copy, proceeding to tanker.", false},
	{6, "Command, {cs}, established on the tanker track.", "{cs}, Command, copy, call when complete.", false},
	{0, "Command, {cs}, fuel state ten point one, continuing.", "{cs}, Command, roger, continue.", false},
	{1, "Command, {cs}, request ten more minutes on station.", "{cs}, Command, approved, ten minutes.", false},
	{2, "Command, {cs}, words for us?", "{cs}, Command, negative, no change to your tasking.", false},
	{3, "Command, {cs}, declaring an emergency, request bearing to nearest field.", "{cs}, Command, {field} is nearest, squawk seventy seven hundred. {field} traffic has been alerted.", false},
	{4, "Command, {cs}, flight of three A-10s, proceeding to IP Budweiser.", "{cs}, Command, copy check in with Assassin one one.", false},
	{5, "Command, {cs}, heavy chop in the climb, request alternate route.", "{cs}, Command, roger, alternate approved.", false},
	{6, "Command, {cs}, rejoined, flight is complete.", "{cs}, Command, copy, flight complete.", false},
	{0, "Command, {cs}, request to switch frequencies, back in five.", "{cs}, Command, approved, report back up.", false},
	{1, "Command, {cs}, back on your frequency.", "{cs}, Command, welcome back.", false},
	{2, "Command, {cs}, on station, two ship Hornets, request tasking.", "{cs}, Command, contact Rattler one two on button five for tasking.", false},
	{5, "Command, {cs}, four ship Vipers, SEAD loadout, request tasking.", "{cs}, Command, proceed to point Granite, check in with Viking two one.", false},
	{0, "Command, {cs}, playtime two zero minutes, request tasking.", "{cs}, Command, push to kill box Bravo seven, check in with Hammer two two.", false},
	{6, "Command, {cs}, two ship, CAS loadout, request JTAC.", "{cs}, Command, hold at IP Coors, contact Tusker one four on button six.", false},
	{1, "Command, {cs}, task complete, request further tasking.", "{cs}, Command, proceed to holding point Cobalt, expect tasking from Deadeye.", false},
	{4, "Command, {cs}, two ship Hogs, request strike tasking.", "{cs}, Command, check in with Pitbull one one, target area Juliet.", false},
	{3, "Command, {cs}, established at Kodiak, ready for tasking.", "{cs}, Command, contact Spartan three one for a nine line.", false},
	{2, "Command, {cs}, recce pod, request reconnaissance tasking.", "{cs}, Command, route Tango, check in with Raven two one.", false},
	{6, "{cs}, Command, Hatchet two two reports troops in contact in sector Willow, you are cleared to their frequency.", "Command, {cs}, copy, Hatchet two two, Gypsy flight has it.", true},
	{4, "{cs}, Command, Wolfpack one three has troops in contact in sector Maple, Bruiser flight is tasked.", "Command, {cs}, Bruiser flight copies, taking it.", true},
	{2, "{cs}, Command, Bulldog four one has troops in contact in sector Cedar, Mako flight is assigned.", "Command, {cs}, Mako flight assigned, switching to Bulldog.", true},
	{0, "{cs}, Command, Reaper one six reports troops in contact in sector Aspen, Halo flight is tasked, no other flights required.", "Command, {cs}, Halo flight copies, no other flights required.", true},
	{5, "{cs}, Command, Saber three four reports troops in contact in sector Birch and requests a show of force, Sting flight is tasked.", "Command, {cs}, Sting flight copies, show of force for Saber three four.", true},
}

// chatterFields is the field {field} names, by theatre. A theatre not listed
// does not use lines that name one.
var chatterFields = map[string]string{
	"caucasus":      "Batumi",
	"kola":          "Andoya",
	"kola-foothold": "Andoya",
}

// chatterTICOneIn: one call in this many is a troops-in-contact one (operator:
// "play them less often than the other rows").
const chatterTICOneIn = 12

// chatterFor is the exchanges for a theatre, with {field} filled in.
func chatterFor(theatre string) []chatterExchange {
	field := chatterFields[strings.ToLower(strings.TrimSpace(theatre))]
	var out []chatterExchange
	for _, e := range chatterExchanges {
		if field == "" && strings.Contains(e.first+e.answer, "{field}") {
			continue
		}
		e.first = strings.ReplaceAll(e.first, "{field}", field)
		e.answer = strings.ReplaceAll(e.answer, "{field}", field)
		out = append(out, e)
	}
	return out
}

// pickChatter is a random exchange from a flight other than the one that spoke
// last (-1: none yet).
func pickChatter(list []chatterExchange, lastFlight int) chatterExchange {
	tic := rand.Intn(chatterTICOneIn) == 0
	for {
		e := list[rand.Intn(len(list))]
		if e.commandFirst == tic && e.flight != lastFlight {
			return e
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
	pilot   time.Time       // last audio that was not ours at all
	players map[string]bool // SRS clients in an aircraft
}

var commandNet = &chatterNet{players: map[string]bool{}}

func (n *chatterNet) noteAudio(srsName string) {
	if isChatterCall(srsName) || towerChatter.ownPilot(srsName) {
		return
	}
	ours := srsName == flagCommandName || (srsName == "" && ownTXOnAir(commandFreqMHz()))
	n.mu.Lock()
	defer n.mu.Unlock()
	n.heard = time.Now()
	if !ours {
		n.pilot = n.heard
	}
}

// pilotSince: someone other than us has keyed since then.
func (n *chatterNet) pilotSince(at time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.pilot.After(at)
}

func commandFreqMHz() float64 {
	f, _ := strconv.ParseFloat(flagCommandFreq, 64)
	return f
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

func chatterLines(f chatterFlight, e chatterExchange) (first, answer string) {
	return strings.ReplaceAll(e.first, "{cs}", f.spoken), strings.ReplaceAll(e.answer, "{cs}", f.spoken)
}

// runCommandChatter transmits until ctx ends. The lines are fixed, so each is
// rendered once and kept on disk (tts_disk.go).
func runCommandChatter(ctx context.Context, apiKey, theatre string, freqMHz float64, channelName string, command voiceProfile, srsHost, srsPort, externalAudioPath string) {
	log.Info().Float64("freq", freqMHz).Msg("Command: fake radio traffic on")
	wait := chatterMinGap
	list := chatterFor(theatre)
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
		e := pickChatter(list, last)
		last = e.flight
		f := chatterFlights[e.flight]
		first, answer := chatterLines(f, e)
		// who speaks first: the flight, except when Command makes the call
		voices := [2]voiceProfile{chatterVoice(f), command}
		names := [2]string{f.name, channelName}
		if e.commandFirst {
			voices[0], voices[1] = voices[1], voices[0]
			names[0], names[1] = names[1], names[0]
		}
		firstMP3, err := synthesizeSpeechKept(ctx, apiKey, first, voices[0])
		if err != nil {
			log.Warn().Err(err).Msg("Chatter TTS failed")
			continue
		}
		answerMP3, err := synthesizeSpeechKept(ctx, apiKey, answer, voices[1])
		if err != nil {
			log.Warn().Err(err).Msg("Chatter TTS failed")
			continue
		}
		// Speech takes a moment to render: look again before keying.
		if !chatterAllowed(commandNet, freqMHz, installDir(), time.Now()) {
			continue
		}
		started := time.Now()
		log.Info().Str("flight", f.name).Str("line", first).Msg("Chatter on air")
		noteOwnTX(freqMHz, first)
		transmitExternalAudioFile(ctx, firstMP3, freqMHz, names[0], srsHost, srsPort, externalAudioPath)
		// A real pilot keyed up meanwhile: leave the net to them.
		if commandNet.lastHeard().After(started) {
			continue
		}
		noteOwnTX(freqMHz, answer)
		transmitExternalAudioFile(ctx, answerMP3, freqMHz, names[1], srsHost, srsPort, externalAudioPath)
	}
}
