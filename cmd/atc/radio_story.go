package main

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/vsfg7/atc/pkg/story"
)

// Radio story (operator 2026-12-30): a mission's own war traffic on Command
// and the home tower, from stories\*.txt (pkg/story), started and stopped on
// the launcher's Radio Story tab. The launcher writes radio_story.json beside
// atc.exe; Command and the tower each say their own frequency's lines and
// report in radio_story_<station>.json. Real pilots come first, as for the AI
// flights in tower_chatter.go, whose SRS-name guard this shares.

var (
	flagRadioStory bool
	storyFeed      atomic.Pointer[story.Feed] // fed by the Tacview readers
)

const (
	storyControlFile = "radio_story.json"
	storyQuiet       = 8 * time.Second
)

// storyControl is what the launcher's tab wrote last.
type storyControl struct {
	Story   string `json:"story"`
	Run     bool   `json:"run"`
	Session int64  `json:"session"` // changes with every Start
	Play    string `json:"play"`    // "Play now": a line id
	PlayAt  int64  `json:"playAt"`  // unix ms, so the same line can be asked for twice
}

// storyReport is one station's report to the tab.
type storyReport struct {
	Station string      `json:"station"`
	Updated int64       `json:"updated"` // unix s
	Note    string      `json:"note,omitempty"`
	Saved   story.Saved `json:"saved"`
}

// storyVoices are the names a story file can give a voice.
var storyVoices = map[string]string{
	"eric": elEric, "brian": elBrian, "hank": elHank, "charlie": elCharlie, "daniel": elDaniel,
	"adam": elAdam, "george": elGeorge, "gideon": elGideon, "roger": elRoger, "lily": elLily, "brad": elBrad,
}

func storyVoice(name string) voiceProfile {
	return voiceProfile{voice: "echo", speed: 1.15, eleven: elevenVoice{
		ID: storyVoices[name], Name: "Story", Stability: 0.45, Style: 0.3, Speed: 1.15, Model: elFlash}}
}

func storyTacview(line string) {
	if f := storyFeed.Load(); f != nil {
		f.Line(line)
	}
}

func storyTacviewConnected() {
	if f := storyFeed.Load(); f != nil {
		f.Connected()
	}
}

// storyStation is how a radio story gets on one frequency.
type storyStation struct {
	key     string // "command", "tower" or "radar"
	srsName string // our own SRS client name there
	voice   func() voiceProfile
	quiet   func() bool                // nobody is talking or waiting for an answer
	pilotAt func(since time.Time) bool // a real pilot has keyed since
	// air runs one exchange on the transmitter; send plays a clip under a name.
	air func(play func(send func(mp3 []byte, name, text string, own bool)))
}

// loadStory is the story for this theatre (and, for a tower, this field).
func loadStory(id, theatre, icao string) *story.Story {
	return loadStoryIn(filepath.Join(installDir(), "stories"), id, theatre, icao)
}

func loadStoryIn(dir, id, theatre, icao string) *story.Story {
	all, errs := story.Dir(dir)
	for _, err := range errs {
		log.Warn().Err(err).Msg("Radio story file not usable")
	}
	for _, s := range all {
		if (id == "" || s.ID == id) && s.Theatre == theatre && (icao == "" || s.Home == icao) {
			return s
		}
	}
	return nil
}

// storyMissionFits: the DCS server has the story's mission loaded, as far as
// its hook says.
func storyMissionFits(s *story.Story, dir string) bool {
	name := storyMission(dir)
	return name == "" || s.Fits(name)
}

func storyMission(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "current_mission.txt"))
	name := strings.TrimSpace(string(b))
	if err != nil || name == "" {
		return ""
	}
	return filepath.Base(strings.ReplaceAll(name, `\`, "/"))
}

// storyMissionLoaded: the loaded mission is known and has a story here.
func storyMissionLoaded(theatre, dir string) bool {
	name := storyMission(dir)
	if name == "" {
		return false
	}
	all, _ := story.Dir(filepath.Join(dir, "stories"))
	for _, s := range all {
		if s.Theatre == theatre && s.Fits(name) {
			return true
		}
	}
	return false
}

func readStoryControl(dir string) (c storyControl) {
	if b, err := os.ReadFile(filepath.Join(dir, storyControlFile)); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func storyReportPath(dir, station string) string {
	return filepath.Join(dir, "radio_story_"+station+".json")
}

func writeStoryReport(dir string, r storyReport) {
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	path := storyReportPath(dir, r.Station)
	if os.WriteFile(path+".tmp", b, 0644) == nil {
		_ = os.Rename(path+".tmp", path)
	}
}

// runRadioStory says one station's lines until ctx ends.
func runRadioStory(ctx context.Context, apiKey, theatre, icao string, st storyStation) {
	dir := installDir()
	ctl := readStoryControl(dir)
	s := loadStory(ctl.Story, theatre, icao)
	if s == nil {
		if s = loadStory("", theatre, icao); s == nil {
			log.Info().Str("theatre", theatre).Msg("Radio story: none for this theatre")
			return
		}
	}
	engine := func(s *story.Story) *story.Engine {
		e := story.NewEngine(s, st.key)
		var old storyReport
		if b, err := os.ReadFile(storyReportPath(dir, st.key)); err == nil && json.Unmarshal(b, &old) == nil {
			e.Restore(old.Saved)
		}
		storyFeed.Store(e.Feed)
		return e
	}
	e := engine(s)
	log.Info().Str("story", s.Title).Str("station", st.key).Msg("Radio story ready")
	played, warmed, fits := ctl.PlayAt, int64(0), true
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for n := 0; ; n++ {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		ctl = readStoryControl(dir)
		if ctl.Story != "" && ctl.Story != s.ID {
			if other := loadStory(ctl.Story, theatre, icao); other != nil {
				s = other
				if next := story.NewEngine(s, st.key); next.Follow(e) {
					e = next
				} else {
					e = engine(s) // positions arrive with the next Tacview connection
				}
			}
		}
		if n%5 == 0 {
			fits = storyMissionFits(s, dir)
		}
		note := ""
		if !fits || e.WrongMission() {
			note = "The server has a different mission loaded"
		}
		e.Control(ctl.Run && fits, ctl.Session)
		if ctl.Run && warmed != ctl.Session {
			warmed = ctl.Session
			go warmStory(ctx, apiKey, s, st)
		}
		line := e.Next()
		if ctl.PlayAt != played { // Play now
			for _, l := range s.Lines {
				if l.ID == ctl.Play && l.Station == st.key {
					line = l
				}
			}
			if line == nil || line.ID != ctl.Play || time.Since(time.UnixMilli(ctl.PlayAt)) > 45*time.Second {
				played = ctl.PlayAt
			}
		}
		if line != nil && st.quiet() {
			asked := ctl.PlayAt != played && line.ID == ctl.Play
			sayStoryLine(ctx, apiKey, e, line, st, asked)
			if asked {
				played = ctl.PlayAt
			}
			n = -1 // report now
		}
		if n%5 == 0 || n < 0 {
			writeStoryReport(dir, storyReport{Station: st.key, Updated: time.Now().Unix(), Note: note, Saved: e.Snapshot()})
		}
	}
}

func storyClip(ctx context.Context, apiKey string, s *story.Story, l *story.Line, y story.Say, text string, st storyStation) ([]byte, error) {
	v := st.voice()
	if y.Speaker != s.Own(l) {
		v = storyVoice(s.Voices[y.Speaker])
	}
	if strings.Contains(y.Text, "{") { // a callsign in it: not worth disk
		return synthesizeSpeech(ctx, apiKey, text, v)
	}
	return synthesizeSpeechKept(ctx, apiKey, text, v)
}

// warmStory renders the fixed lines ahead, so none is late for its moment.
func warmStory(ctx context.Context, apiKey string, s *story.Story, st storyStation) {
	for _, l := range s.Lines {
		if l.Station != st.key {
			continue
		}
		for _, y := range l.Says {
			if ctx.Err() != nil || strings.Contains(y.Text, "{") {
				continue
			}
			if _, err := storyClip(ctx, apiKey, s, l, y, y.Text, st); err != nil {
				log.Warn().Err(err).Str("line", l.ID).Msg("Radio story TTS failed")
			}
		}
	}
}

func sayStoryLine(ctx context.Context, apiKey string, e *story.Engine, l *story.Line, st storyStation, asked bool) {
	clips, texts := make([][]byte, len(l.Says)), make([]string, len(l.Says))
	for i, y := range l.Says {
		texts[i] = e.Text(l, y.Text)
		ttsCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		mp3, err := storyClip(ttsCtx, apiKey, e.S, l, y, texts[i], st)
		cancel()
		if err != nil {
			log.Warn().Err(err).Str("line", l.ID).Msg("Radio story TTS failed")
			if asked {
				return
			}
			time.Sleep(5 * time.Second) // it is tried again until it is too late
			return
		}
		clips[i] = mp3
	}
	// Rendering takes a moment: look again.
	if !st.quiet() || (!asked && !e.StillFits(l)) {
		return
	}
	e.Played(l.ID)
	st.air(func(send func(mp3 []byte, name, text string, own bool)) {
		started := time.Now()
		for i, y := range l.Says {
			if i > 0 && st.pilotAt(started) {
				log.Info().Str("line", l.ID).Msg("Radio story reply dropped - a pilot is on the net")
				return
			}
			log.Info().Str("line", l.ID).Str("speaker", y.Speaker).Str("text", texts[i]).Msg("Radio story on air")
			own := y.Speaker == e.S.Own(l)
			name := st.srsName
			if !own {
				name = y.Speaker
				towerChatter.setOnAir(name, true)
			}
			send(clips[i], name, texts[i], own)
			if !own {
				towerChatter.setOnAir(name, false)
			}
		}
	})
}

// startCommandStory runs the story on Command's frequency.
func startCommandStory(ctx context.Context, apiKey string, freqMHz float64, tracker *pilotTracker, srsHost, srsPort string) {
	go runRadioStory(ctx, apiKey, strings.ToLower(flagMap), "", storyStation{
		key: "command", srsName: flagCommandName,
		voice: func() voiceProfile { return commandVoice(flagCommandVoice) },
		quiet: func() bool {
			return commandNet.playerCount() > 0 && !ownTXOnAir(freqMHz) && time.Since(commandNet.lastHeard()) >= storyQuiet &&
				(tracker == nil || tracker.inFlight.Load() == 0)
		},
		pilotAt: func(since time.Time) bool { return commandNet.pilotSince(since) },
		air: func(play func(func([]byte, string, string, bool))) {
			play(func(mp3 []byte, name, text string, _ bool) {
				noteOwnTX(freqMHz, text)
				transmitExternalAudioFile(ctx, mp3, freqMHz, name, srsHost, srsPort, flagExternalAudio)
			})
		},
	})
}

// startRadarStory runs it on the GCI's frequency, between the GCI's own calls.
// Nothing is said, or paid for, while no pilot is tuned in or no AWACS is up.
func startRadarStory(ctx context.Context, apiKey string, air chan<- func(), inFlight *atomic.Int32, heard *atomic.Int64, onStation func() bool) {
	srsHost, srsPort, _ := net.SplitHostPort(flagSRSAddr)
	go runRadioStory(ctx, apiKey, strings.ToLower(flagMap), "", storyStation{
		key: "radar", srsName: flagGCICallsign, voice: gciVoice,
		quiet: func() bool {
			return gciSRSBook.HumansOnFrequency() > 0 && onStation() && inFlight.Load() == 0 && !ownTXOnAir(flagGCIFreq) &&
				time.Since(time.UnixMilli(heard.Load())) >= storyQuiet
		},
		pilotAt: func(since time.Time) bool { return time.UnixMilli(heard.Load()).After(since) },
		air: func(play func(func([]byte, string, string, bool))) {
			done := make(chan struct{})
			run := func() {
				defer close(done)
				play(func(mp3 []byte, name, text string, _ bool) {
					broadcastLog("tx", flagGCICallsign+" TX → "+text)
					noteOwnTX(flagGCIFreq, text)
					transmitExternalAudioFile(ctx, mp3, flagGCIFreq, name, srsHost, srsPort, flagExternalAudio)
				})
			}
			select {
			case air <- run:
				select {
				case <-done:
				case <-ctx.Done():
				}
			case <-ctx.Done():
			}
		},
	})
}

// startTowerStory runs it on the tower's, through the tower's one transmitter.
func startTowerStory(ctx context.Context, apiKey, theatre, icao string, freqMHz float64, txChan chan<- towerTX, txCooldown *int64, srsHost, srsPort string) {
	towerChatter.mu.Lock()
	towerChatter.freq = freqMHz
	towerChatter.mu.Unlock()
	go runRadioStory(ctx, apiKey, theatre, icao, storyStation{
		key: "tower", srsName: icao + "-ATC",
		voice:   func() voiceProfile { return towerShiftProfile(currentTowerVoice(), time.Now()) },
		quiet:   func() bool { return len(txChan) == 0 && towerChatter.netQuiet(time.Now()) },
		pilotAt: towerChatter.heardSince,
		air: func(play func(func([]byte, string, string, bool))) {
			done := make(chan struct{})
			run := func() {
				play(func(mp3 []byte, name, text string, own bool) {
					noteOwnTX(freqMHz, text)
					if own {
						atomic.StoreInt64(txCooldown, time.Now().Add(estimateTTSDuration(text)).UnixNano())
					}
					eaCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
					defer cancel()
					transmitExternalAudioFile(eaCtx, mp3, freqMHz, name, srsHost, srsPort, flagExternalAudio)
				})
				towerChatter.mu.Lock()
				towerChatter.ended = time.Now()
				towerChatter.mu.Unlock()
			}
			select {
			case txChan <- towerTX{run: run, aiDone: done}:
				select {
				case <-done:
				case <-ctx.Done():
				}
			case <-ctx.Done():
			}
		},
	})
}
