package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/vsfg7/atc/pkg/controller"
)

// towerDashboardPortByICAO is the tower dashboard port per field: ATIS polls
// it to keep the broadcast runway on the tower's. The table lives in
// pkg/airfield so the launcher's generated start files use the same ports.
var towerDashboardPortByICAO = airfield.DashboardPorts

// fetchTowerRunway returns the active runway reported by the tower /status
// endpoint for the given ICAO, or "" when there's no paired tower (Liwa,
// Kish) or the tower is offline. Short timeout — we never want ATIS to
// stall its broadcast cadence on a hung HTTP call.
func fetchTowerRunway(icao string) string {
	port, ok := towerDashboardPortByICAO[icao]
	if !ok {
		return ""
	}
	client := http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://localhost:%d/status", port))
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var data struct {
		Tower struct {
			ActiveRunway string `json:"activeRunway"`
		} `json:"tower"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return ""
	}
	return data.Tower.ActiveRunway
}

type towerWeather struct {
	WindDir, WindKts, CeilFt, VisNm, AltInHg float64
	IsNight                                  bool
}

// fetchTowerWeather pulls the live weather block from the paired tower's
// /status. Returns ok=false for Liwa/Kish (no paired tower) or any HTTP
// failure. Sanity-guarded — altimeter outside [25,32] inHg means the tower
// hasn't seeded weather yet, so we skip rather than zero out the ATIS state.
func fetchTowerWeather(icao string) (towerWeather, bool) {
	var zero towerWeather
	port, ok := towerDashboardPortByICAO[icao]
	if !ok {
		return zero, false
	}
	client := http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://localhost:%d/status", port))
	if err != nil {
		return zero, false
	}
	defer resp.Body.Close()
	var data struct {
		Tower struct {
			CeilingFt     float64 `json:"ceilingFt"`
			VisibNm       float64 `json:"visibNm"`
			AltimeterInHg float64 `json:"altimeterInHg"`
			WindDir       float64 `json:"windDir"`
			WindKts       float64 `json:"windKts"`
			IsNight       bool    `json:"isNight"`
		} `json:"tower"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return zero, false
	}
	t := data.Tower
	if t.AltimeterInHg < 25.0 || t.AltimeterInHg > 32.0 {
		return zero, false
	}
	return towerWeather{
		WindDir: t.WindDir, WindKts: t.WindKts,
		CeilFt: t.CeilingFt, VisNm: t.VisibNm,
		AltInHg: t.AltimeterInHg, IsNight: t.IsNight,
	}, true
}

type atisStation struct {
	Name      string
	FreqMHz   float64
	Voice     string
	ICAO      string  // for RealWeather lookup
	Advisory  string  // static advisory text
	ILS       string  // e.g. "ILS 110.70 RWY 09. ILS 110.75 RWY 27."
	TACAN     string  // e.g. "TACAN 99X."
	// Lang overrides the theatre's second broadcast language for this one
	// field. Empty means "use the theatre default" (atisSecondLangForMap), which
	// is right for a single-country map. "English" means English only — no
	// second pass at all. Set per-field where one theatre spans several
	// countries; Syria is the case that forced it.
	Lang      string
	// Style overrides --voice-style-atis for this one station (the gpt-4o-mini-tts
	// instructions). Empty = the shared ATIS delivery. Akrotiri uses it for a
	// British female read (operator 2026-09-19).
	Style     string
}

type atisState struct {
	mu          sync.Mutex
	ident       int     // 0=Alpha, 1=Bravo... cycles 0-25
	altimeter   float64
	windFrom    float64
	windKts     float64
	ceilingFt    float64
	visNm        float64
	activeRwy    string
	lastTowerRwy string // last non-empty runway the paired tower reported; held across a blip
	cachedMP3    []byte
	cachePath    string
}

func (s *atisState) weatherKey() string {
	return fmt.Sprintf("%.2f|%.0f|%.0f|%.0f|%s|%s", s.altimeter, s.windFrom, s.windKts, s.ceilingFt, s.activeRwy, atisLowVis(s.visNm))
}

// atisLowVis is the visibility as ATIS reads it, in statute miles, "" when it is
// good enough to leave out. Under about two miles in a DCS mission is fog.
func atisLowVis(visNm float64) string {
	sm := visNm * 1.15078
	switch {
	case visNm <= 0 || sm >= 5:
		return ""
	case sm < 0.375:
		return "visibility one quarter mile in fog"
	case sm < 0.625:
		return "visibility one half mile in fog"
	case sm < 0.875:
		return "visibility three quarters of a mile in fog"
	case sm < 1.5:
		return "visibility one mile in fog"
	case sm < 2.5:
		return "visibility two miles in fog"
	}
	return fmt.Sprintf("visibility %.0f miles", sm)
}

func identWord(n int) string {
	words := []string{"Alpha","Bravo","Charlie","Delta","Echo","Foxtrot","Golf","Hotel",
		"India","Juliet","Kilo","Lima","Mike","November","Oscar","Papa",
		"Quebec","Romeo","Sierra","Tango","Uniform","Victor","Whiskey","X-ray","Yankee","Zulu"}
	if n < 0 || n >= len(words) { return "Alpha" }
	return words[n]
}

// spellRunwayWords verbalizes a runway designator ("27" -> "two seven",
// "31L" -> "three one left") for ATIS speech. Mirrors composer.spellRunway,
// which is unexported, to keep ATIS runway phrasing identical to the tower's.
func spellRunwayWords(designator string) string {
	suffix := ""
	digits := designator
	switch {
	case strings.HasSuffix(designator, "L"):
		suffix = " left"
		digits = designator[:len(designator)-1]
	case strings.HasSuffix(designator, "R"):
		suffix = " right"
		digits = designator[:len(designator)-1]
	case strings.HasSuffix(designator, "C"):
		suffix = " center"
		digits = designator[:len(designator)-1]
	}
	dw := map[rune]string{
		'0': "zero", '1': "one", '2': "two", '3': "three",
		'4': "four", '5': "five", '6': "six", '7': "seven",
		'8': "eight", '9': "niner",
	}
	spoken := make([]string, 0, len(digits))
	for _, d := range digits {
		if w, ok := dw[d]; ok {
			spoken = append(spoken, w)
		}
	}
	return strings.Join(spoken, " ") + suffix
}

func buildATISText(station *atisStation, state *atisState) string {
	return buildATISTextIdent(station, state, identWord(state.ident))
}

// buildATISTextIdent is the ATIS read with ident as the information letter.
func buildATISTextIdent(station *atisStation, state *atisState, ident string) string {
	windStr := fmt.Sprintf("wind %03.0f at %d", state.windFrom, int(state.windKts))
	if state.windKts < 3 { windStr = "wind calm" }
	altStr := fmt.Sprintf("%.2f", state.altimeter)
	ceilStr := ""
	if state.ceilingFt > 0 && state.ceilingFt < 9999 {
		ceilStr = fmt.Sprintf(", ceiling %d", int(state.ceilingFt/100)*100)
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%s information %s. ", station.Name, ident))
	if station.TACAN != "" { sb.WriteString(station.TACAN + " ") }
	if station.ILS != "" { sb.WriteString(station.ILS + " ") }
	visStr := atisLowVis(state.visNm)
	if visStr != "" {
		visStr = ", " + visStr
	}
	sb.WriteString(fmt.Sprintf("%s%s%s. Altimeter %s. ", windStr, visStr, ceilStr, altStr))
	if state.visNm > 0 && state.visNm < 3 && station.ILS != "" { // the tower clears straight-in only
		sb.WriteString("Instrument conditions, expect an ILS approach. ")
	}
	// Announce the live active runway pulled from the paired tower (state.activeRwy
	// is synced via fetchTowerRunway each broadcast). Only stations that have a
	// paired tower get a runway line — Liwa/Kish are advisory-only and have no
	// authoritative runway to mirror.
	if _, paired := towerDashboardPortByICAO[station.ICAO]; paired && state.activeRwy != "" {
		sb.WriteString(fmt.Sprintf("Active runway %s. ", spellRunwayWords(state.activeRwy)))
	}
	sb.WriteString(station.Advisory + " ")
	sb.WriteString(fmt.Sprintf("Advise on initial contact you have information %s.", ident))
	text := sb.String()
	log.Debug().Str("station", station.Name).Str("text", text).Msg("ATIS text built")
	return text
}

// atisLoop broadcasts a single ATIS station. Caches MP3 to disk per weather state.
func atisLoop(ctx context.Context, station *atisStation, apiKey, eamPassword, srsAddr string,
	atcCtrl *controller.ATCController, broadcastIntervalSec int) {

	cacheDir := filepath.Join(installDir(), "atis_cache")
	os.MkdirAll(cacheDir, 0755)

	state := &atisState{
		// Bilingual cache file — different from old "atis_<ICAO>.mp3" so the
		// English-only caches from before the EN+AR change get superseded
		// on first run instead of replayed indefinitely.
		cachePath: filepath.Join(cacheDir, fmt.Sprintf("atis_%s_bilingual.mp3", station.ICAO)),
	}

	// Load cached MP3 from disk if exists
	if data, err := os.ReadFile(state.cachePath); err == nil {
		state.cachedMP3 = data
		log.Info().Str("station", station.Name).Msg("ATIS loaded from disk cache")
	}

	srsHost, srsPort, _ := net.SplitHostPort(srsAddr)
	lastKey, usualAdvisory := "", station.Advisory
	ticker := time.NewTicker(time.Duration(broadcastIntervalSec) * time.Second)
	defer ticker.Stop()

	var broadcasting sync.Mutex

	broadcast := func() {
		if !broadcasting.TryLock() {
			log.Warn().Str("station", station.Name).Msg("ATIS broadcast already in progress — skipping")
			return
		}
		defer broadcasting.Unlock()
		// Sync weather from the paired tower before reading our own controller
		// state. Stations with no paired tower (Liwa, Kish) keep the boot
		// --static-* values. Mirrors the runway-poll pattern below.
		if tw, ok := fetchTowerWeather(station.ICAO); ok {
			atcCtrl.SetFullWeather(tw.WindDir, tw.WindKts, tw.CeilFt, tw.VisNm, tw.AltInHg, tw.IsNight)
		}
		state.mu.Lock()
		// Update weather from controller
		ceil, alt := atcCtrl.GetWeatherState()
		state.altimeter = alt
		state.ceilingFt = ceil
		state.visNm = atcCtrl.GetVisibilityNm()
		// Get wind from airfield state
		state.windFrom = atcCtrl.GetWindFrom()
		state.windKts  = atcCtrl.GetWindKts()
		state.activeRwy = atcCtrl.GetActiveRunway()
		// The paired tower is the single source of truth for the active runway
		// (wind-driven in UpdateWeather, or set via the launcher /runway
		// dropdown). Mirror it so ATIS and ATC never disagree. Stations with no
		// paired tower (Liwa, Kish) have no authority to mirror and keep the
		// atcCtrl value — buildATISText suppresses their runway line anyway.
		if _, paired := towerDashboardPortByICAO[station.ICAO]; paired {
			rwy := fetchTowerRunway(station.ICAO)
			switch {
			case rwy != "":
				// Tower reachable — adopt its runway and remember it. Log only
				// on an actual change (not first acquisition) so runway
				// transitions are traceable in the log.
				if state.lastTowerRwy != "" && rwy != state.lastTowerRwy {
					log.Info().Str("station", station.Name).Str("icao", station.ICAO).
						Str("from", state.lastTowerRwy).Str("to", rwy).
						Msg("ATIS picked up runway change from tower")
				}
				state.lastTowerRwy = rwy
				state.activeRwy = rwy
			case state.lastTowerRwy != "":
				// Tower momentarily unreachable — hold the last runway it
				// reported rather than fall back to atcCtrl, whose shared
				// static controller is pinned to OMDM's airfield/wind and would
				// broadcast a runway the tower is not using. Converges on the
				// next reachable poll.
				log.Warn().Str("station", station.Name).Str("icao", station.ICAO).
					Str("runway", state.lastTowerRwy).
					Msg("paired tower unreachable — holding last known runway for ATIS")
				state.activeRwy = state.lastTowerRwy
			default:
				// Never reached the tower yet (ATIS starts before the towers).
				// Suppress the runway line rather than speak the cross-airfield
				// static fallback; buildATISText skips it when empty.
				state.activeRwy = ""
			}
		}

		station.Advisory = atisAdvisory(usualAdvisory, roleTheatre, installDir())
		currentKey := state.weatherKey() + station.Advisory
		weatherChanged := currentKey != lastKey

		// Regenerate TTS if weather changed or no cache yet - or replay the
		// recording of these same words if one was made before (atis_library.go).
		libKey := ""
		if weatherChanged || state.cachedMP3 == nil {
			secondLang, wantSecond := atisSecondLang(station, flagMap)
			libKey = atisLibraryKey(station, state, secondLang, wantSecond)
			if mp3, ident, ok := atisLibraryGet(station.ICAO, libKey); ok {
				log.Info().Str("station", station.Name).Str("ident", identWord(ident)).
					Bool("weatherChanged", weatherChanged).Msg("ATIS replaying an earlier recording - no TTS")
				state.cachedMP3 = mp3
				_ = os.WriteFile(state.cachePath, mp3, 0644)
				state.ident = (ident + 1) % 26
				lastKey = currentKey
				mp3Out := state.cachedMP3
				state.mu.Unlock()
				transmitExternalAudioFile(ctx, mp3Out, station.FreqMHz, station.Name, srsHost, srsPort,
					flagExternalAudio)
				return
			}
		}
		if weatherChanged || state.cachedMP3 == nil {
			enText := buildATISText(station, state)
			secondLang, wantSecond := atisSecondLang(station, flagMap)
			langField := secondLang
			if !wantSecond {
				langField = "none (English only)"
			}
			log.Info().Str("station", station.Name).Str("ident", identWord(state.ident)).
				Str("secondLang", langField).
				Bool("weatherChanged", weatherChanged).Msg("ATIS generating new audio")

			enMP3, err := atisSynthesize(ctx, apiKey, enText, atisEnglishVoice(station), station.Name, "English")
			if err != nil {
				log.Error().Err(err).Str("station", station.Name).Msg("ATIS English TTS failed")
				state.mu.Unlock()
				return
			}

			// Translate to the theatre's local language and synthesize. Failures
			// degrade gracefully to English-only — no broadcast disruption.
			var l2MP3 []byte
			if wantSecond {
				if l2Text, terr := atisTranslate(ctx, apiKey, enText, secondLang, station.Name); terr != nil {
					log.Warn().Err(terr).Str("station", station.Name).Str("lang", secondLang).Msg("ATIS local-language translate failed — broadcasting English only")
				} else if mp3, mErr := atisSynthesize(ctx, apiKey, l2Text, atisVoiceFor(station), station.Name, secondLang); mErr != nil {
					log.Warn().Err(mErr).Str("station", station.Name).Str("lang", secondLang).Msg("ATIS local-language TTS failed — broadcasting English only")
				} else {
					l2MP3 = mp3
				}
			}

			// Merge EN + local through ffmpeg so the result is a single
			// re-encoded MP3 stream. The previous byte-concat approach (two MP3
			// files stitched at the byte level) caused DCS-SR-ExternalAudio's
			// decoder to play both languages simultaneously — apparently
			// because the second file's ID3 header looked like a new parallel
			// stream. Re-encoding via ffmpeg with a brief silence guarantees
			// serial playback. On ffmpeg failure fall back to EN-only rather
			// than risk the overlap bug.
			combined := enMP3
			if l2MP3 != nil && !isWinClip(enMP3) { // the Windows English voices cannot read the local language
				if merged, mErr := concatMP3WithSilence(enMP3, l2MP3, flagFFmpeg, 1.2); mErr == nil {
					combined = merged
				} else {
					log.Warn().Err(mErr).Str("station", station.Name).
						Msg("EN + local ffmpeg concat failed — broadcasting English only")
				}
			}

			state.cachedMP3 = combined
			_ = os.WriteFile(state.cachePath, combined, 0644)
			if !isWinClip(combined) {
				atisLibraryPut(station.ICAO, libKey, state.ident, combined)
			}
			if weatherChanged {
				state.ident = (state.ident + 1) % 26
				lastKey = currentKey
			}
		} else {
			log.Debug().Str("station", station.Name).Msg("ATIS weather unchanged — rebroadcasting cached audio")
		}
		// Always broadcast every cycle regardless of weather change

		mp3 := state.cachedMP3
		state.mu.Unlock()

		// Broadcast cached MP3
		transmitExternalAudioFile(ctx, mp3, station.FreqMHz, station.Name, srsHost, srsPort,
			flagExternalAudio)
	}

	// Initial broadcast
	broadcast()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			broadcast()
		}
	}
}

// extractACMIProp extracts a value from ACMI property string.
// e.g. extractACMIProp("T=1.23|45.6|100,Name=Raider032", "Name") → "Raider032"
func extractACMIProp(props, key string) string {
	prefix := key + "="
	for _, field := range strings.Split(props, ",") {
		if strings.HasPrefix(field, prefix) {
			return field[len(prefix):]
		}
	}
	return ""
}

// ── ATIS listener ─────────────────────────────────────────────────────────────
// Connects to SRS on the ATIS frequency, transcribes broadcasts via Whisper,
// parses ceiling/visibility/time, and updates the ATC flight mode (VFR/Night/IMC).

func parseAndUpdateATISReal(text string, atcCtrl *controller.ATCController) {
	lower := strings.ToLower(text)

	// Parse active runway from ATIS — "active runway XX" or "active runway departure XX"
	// or "runway XX" — capture the first runway designator after "runway"
	if idx := strings.Index(lower, "active runway"); idx >= 0 {
		after := strings.TrimSpace(lower[idx+13:])
		// Skip "departure" keyword if present
		after = strings.TrimPrefix(after, "departure")
		after = strings.TrimSpace(after)
		// Extract runway designator — 2 digits + optional L/R/C
		words := strings.Fields(after)
		if len(words) > 0 {
			rwy := strings.ToUpper(words[0])
			// Validate — should be 2-3 chars, start with digit
			if len(rwy) >= 2 && rwy[0] >= '0' && rwy[0] <= '3' {
				log.Info().Str("runway", rwy).Msg("ATIS: active runway parsed")
				atcCtrl.SetActiveRunway(rwy)
			}
		}
	}

	// Parse ceiling — try "ceiling XXXX" first, fall back to "cloud base XXXX"
	// Handles: "ceiling 2900 feet", "ceiling 7 thousand", "cloud base 1900"
	ceilingFt := 9999.0 // default clear
	parseCeilingVal := func(after string) float64 {
		after = strings.TrimSpace(after)
		var val float64
		var unit string
		fmt.Sscanf(after, "%f %s", &val, &unit)
		if val > 10 { // sanity check — must be > 10 to be a real ceiling
			if strings.HasPrefix(unit, "thousand") {
				return val * 1000
			}
			return val
		}
		return 0
	}
	if idx := strings.Index(lower, "ceiling"); idx >= 0 {
		if v := parseCeilingVal(lower[idx+7:]); v > 0 {
			ceilingFt = v
		}
	} else if idx := strings.Index(lower, "cloud base"); idx >= 0 {
		// Fall back to cloud base if no "ceiling" keyword
		if v := parseCeilingVal(lower[idx+10:]); v > 0 {
			ceilingFt = v
		}
	}
	// Only update if we actually parsed a ceiling — don't overwrite good data with 9999
	if ceilingFt == 9999.0 && !strings.Contains(lower, "ceiling") && !strings.Contains(lower, "cloud base") {
		log.Debug().Msg("ATIS: no ceiling data in this broadcast — skipping ceiling update")
		// Don't call UpdateFlightConditions — preserve existing mode
		return
	}

	// Parse visibility — "visibility X miles" or "visibility X"
	visNm := 10.0 // default unlimited
	if idx := strings.Index(lower, "visibility"); idx >= 0 {
		after := lower[idx+10:]
		var miles float64
		if n, _ := fmt.Sscanf(strings.TrimSpace(after), "%f", &miles); n == 1 {
			visNm = miles
		}
	}

	// Night from the sun at the mission time (Tacview); --static-night until
	// Tacview syncs. The server's own clock has nothing to do with DCS time.
	isNight := atcCtrl.IsNight()

	log.Info().
		Float64("ceilingFt", ceilingFt).
		Float64("visNm", visNm).
		Bool("isNight", isNight).
		Msg("ATIS parsed — updating flight conditions")

	atcCtrl.UpdateFlightConditions(ceilingFt, visNm, isNight)
}

// ── Command Channel ───────────────────────────────────────────────────────────
// Listens on the command frequency (default 282.0 MHz), transcribes pilot calls
// via Whisper, and responds with a male OpenAI TTS voice.
//
// Handles: check-in, on-station, off-station, radio check.


// atisSecondLang resolves the second broadcast language for one station: the
// station's own Lang if it sets one, otherwise the theatre default. A station
// whose Lang is "English" broadcasts English only — a second English pass would
// just be the same words twice.
func atisSecondLang(station *atisStation, m string) (string, bool) {
	if station.Lang != "" {
		if strings.EqualFold(station.Lang, "English") {
			return "", false
		}
		return station.Lang, true
	}
	return atisSecondLangForMap(m)
}

// ATIS broadcast cadence, per station.
//
// A bilingual station reads the whole report twice — English, then the local
// language — so its audio runs roughly double. ffprobe over every cached
// station file (2026-09-01): Al Dhafra 71.5s, Minhad 67.7s, Hatay 65.2s,
// against a 45s tick. The worst case is a PG field, not a Syria one — PG has
// been over the tick since bilingual ATIS landed, Syria just made it visible.
//
// When the audio outruns the tick the station stops idling altogether. The loop
// below calls broadcast() synchronously, and time.Ticker's channel is buffered
// depth 1: a tick that fires mid-broadcast sits in that buffer, so the moment
// an over-running transmission returns, the loop selects the already-pending
// tick and
// transmits again with no gap. The result is a ~100% duty cycle — continuous
// TX on the station's frequency and a permanently resident ExternalAudio
// process — not the 45s cadence the number claims.
//
// Note this is NOT the `broadcasting` TryLock path: that mutex guards against
// concurrent entry, which one synchronous caller per station can never cause.
// It has never fired in this deployment — zero "already in progress" lines in
// the whole log history — so don't reach for that warning as the symptom.
//
// 90s clears the 71.5s worst case with ~18s of genuine idle.
// English-only stations keep 45s.
const (
	atisIntervalSec          = 45
	atisIntervalBilingualSec = 90
)

// atisBroadcastIntervalSec returns the tick interval for one station, keyed off
// the same resolver that decides whether it gets a second language at all — so
// a station that drops its second pass (Akrotiri) keeps the fast cadence, and a
// new bilingual field picks up the slow one without touching this code.
func atisBroadcastIntervalSec(station *atisStation, m string) int {
	if _, wantSecond := atisSecondLang(station, m); wantSecond {
		return atisIntervalBilingualSec
	}
	return atisIntervalSec
}

// atisSecondLangForMap returns the non-English language the ATIS also
// broadcasts for a given theatre, plus whether a second pass is wanted at all.
// Persian Gulf → Arabic (local language of the UAE fields); Caucasus → Russian
// (the regional aviation lingua franca on the Black Sea / Georgia map). Keep
// the map aliases in sync with atisStationsForMap.
func atisSecondLangForMap(m string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "ca", "caucasus", "blacksea", "black-sea", "black sea":
		return "Russian", true
	case "germany", "de", "coldwargermany", "cold-war-germany", "cwg":
		return "German", true
	case "iraq", "iq", "or":
		return "Arabic", true
	case "syria", "sy", "easternmed", "eastern-med", "eastern med", "emed":
		// FALLBACK ONLY. The eight fields span Turkey, Israel, Jordan and Cyprus,
		// so there is no single local language and every Syria station sets its
		// own Lang. Arabic here only covers a station added without one.
		return "Arabic", true
	case "kola", "ko", "kolapeninsula", "kola-peninsula", "arctic", "kola-foothold", "kolafoothold", "kola-fh", "kolafh":
		// FALLBACK ONLY. The fields are in Norway and Finland, so every Kola station
		// sets its own Lang. Norwegian here only covers a station added without one.
		return "Norwegian", true
	default: // Persian Gulf
		return "Arabic", true
	}
}

func isGermanyMap(m string) bool {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "germany", "de", "coldwargermany", "cold-war-germany", "cwg":
		return true
	}
	return false
}

// atisStationsForMap returns the ATIS station set for a theatre. Paired-tower
// stations (those whose ICAO is in towerDashboardPortByICAO) mirror their
// tower's live runway; advisory-only stations (Liwa/Kish) keep static text.
const atisWarAdvisory = "NATO combat air operations in progress. Advise information on initial contact."

// atisAdvisory is usual, or the war one while a mission with a radio story is
// loaded: Kola flies both training and war missions.
func atisAdvisory(usual, theatre, dir string) string {
	if storyMissionLoaded(theatre, dir) {
		return atisWarAdvisory
	}
	return usual
}

func atisStationsForMap(m string) []*atisStation {
	advisory := "vSFG-7 training flights in area. Advise information on initial contact."
	if isGermanyMap(m) { // it is a war there (operator 2026-12-30: "not say vSFG-7 training flights")
		advisory = atisWarAdvisory
	}
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "ca", "caucasus", "blacksea", "black-sea", "black sea":
		return []*atisStation{
			{Name: "Batumi ATIS", FreqMHz: 230.000, Voice: "nova", ICAO: "UGSB",
				TACAN: "TACAN 16X.", ILS: "ILS 110.30 runway 13.", Advisory: advisory},
			{Name: "Kobuleti ATIS", FreqMHz: 232.000, Voice: "shimmer", ICAO: "UG5X",
				TACAN: "TACAN 67X.", ILS: "ILS 111.50 runway 07.", Advisory: advisory},
			{Name: "Kutaisi ATIS", FreqMHz: 233.000, Voice: "alloy", ICAO: "UGKO",
				TACAN: "TACAN 44X. VOR 113.6.", ILS: "ILS 109.75 runway 07.", Advisory: advisory},
			{Name: "Senaki ATIS", FreqMHz: 234.000, Voice: "echo", ICAO: "UGKS",
				TACAN: "TACAN 31X.", ILS: "ILS 108.90 runway 09.", Advisory: advisory},
			// Mozdok took Tbilisi's ATIS and its 237.000 (operator 2026-10-23: "change
			// Tbilisi ATIS for Mozdok"). No ILS at Mozdok. TACAN 38X MZD is a mission
			// unit, in both the BFM mission and Training V1.36 (mission session,
			// 2026-10-23).
			{Name: "Mozdok ATIS", FreqMHz: 237.000, Voice: "onyx", ICAO: "XRMF",
				TACAN: "TACAN 38X.", ILS: "", Advisory: advisory},
		}
	case "germany", "de", "coldwargermany", "cold-war-germany", "cwg":
		return []*atisStation{
			{Name: "Ramstein ATIS", FreqMHz: 248.00, Voice: "nova", ICAO: "ETAR",
				TACAN: "TACAN 81X.", ILS: "ILS 111.50 runway 09. ILS 110.75 runway 27.", Advisory: advisory},
			{Name: "Spangdahlem ATIS", FreqMHz: 248.05, Voice: "shimmer", ICAO: "ETAD",
				TACAN: "TACAN 32X.", ILS: "ILS 109.15 runway 05. ILS 108.10 runway 23.", Advisory: advisory},
			{Name: "Hahn ATIS", FreqMHz: 248.15, Voice: "alloy", ICAO: "EDFH",
				TACAN: "TACAN 24X.", ILS: "ILS 109.30 runway 03. ILS 111.30 runway 21.", Advisory: advisory},
			{Name: "Frankfurt ATIS", FreqMHz: 248.60, Voice: "echo", ICAO: "EDDF",
				TACAN: "TACAN 89X.", ILS: "ILS 110.70 runway 07 left. ILS 110.10 runway 25 right.", Advisory: advisory},
			{Name: "Cologne ATIS", FreqMHz: 248.65, Voice: "fable", ICAO: "EDDK",
				TACAN: "TACAN 25X.", ILS: "ILS 110.90 runway 14 left. ILS 111.10 runway 32 right.", Advisory: advisory},
			{Name: "Dusseldorf ATIS", FreqMHz: 248.70, Voice: "coral", ICAO: "EDDL",
				TACAN: "VOR 115.15.", ILS: "ILS 111.50 runway 05. ILS 109.90 runway 23.", Advisory: advisory},
			{Name: "Hannover ATIS", FreqMHz: 248.85, Voice: "sage", ICAO: "EDDV",
				ILS: "ILS 109.50 runway 09. ILS 108.70 runway 27.", Advisory: advisory},
			{Name: "Hamburg ATIS", FreqMHz: 248.80, Voice: "ash", ICAO: "EDDH",
				TACAN: "VOR 115.80.", ILS: "ILS 110.50 runway 05. ILS 111.50 runway 23.", Advisory: advisory},
		}
	case "iraq", "iq", "or":
		// Only the four Iraq COMM1 fields with a dedicated ATIS frequency on
		// the vSFG-7 presets card broadcast. The other five towers (Baghdad,
		// Bashur, Erbil, Kirkuk, Sulaymaniyah) are tower-only — no ATIS.
		return []*atisStation{
			{Name: "Al Asad ATIS", FreqMHz: 230.100, Voice: "nova", ICAO: "ORAA",
				TACAN: "TACAN 80X.", ILS: "ILS 108.90 runway 09. ILS 108.80 runway 27.", Advisory: advisory},
			{Name: "Al Sahra ATIS", FreqMHz: 230.200, Voice: "shimmer", ICAO: "ORSH",
				Advisory: advisory},
			{Name: "Al Salam ATIS", FreqMHz: 230.300, Voice: "alloy", ICAO: "ORBR",
				Advisory: advisory},
			{Name: "Balad ATIS", FreqMHz: 230.700, Voice: "echo", ICAO: "ORBD",
				TACAN: "VORTAC 114.60.", ILS: "ILS 109.90 runway 15. ILS 109.95 runway 33.", Advisory: advisory},
		}
	case "syria", "sy", "easternmed", "eastern-med", "eastern med", "emed":
		// Frequencies are the ratified vSFG-7 "Hornet Radio Presets - Eastern Med"
		// card. Hatay/Gaziantep/Akrotiri ATIS are ASSIGNED (249.3/249.4/249.5) -- the
		// card gives those three tower-only. Navaids are read from the DCS Syria
		// beacons.lua and CombatWombat's surveyed airfield summary.
		//
		// SECOND LANGUAGE IS PER FIELD HERE, not per theatre: the eight span four
		// countries. Turkish at Incirlik/Hatay/Gaziantep, Hebrew at Ramat David,
		// Greek at Paphos, Arabic at the two Jordanian fields, and English only at
		// Akrotiri -- it is a UK Sovereign Base Area and operates in English.
		return []*atisStation{
			{Name: "Incirlik ATIS", FreqMHz: 360.200, Voice: "nova", ICAO: "LTAG",
				Style: styleATISAccent("Turkish"),
				Lang: "Turkish", // Turkey
				TACAN: "TACAN 21X.", ILS: "ILS 109.30 runway 05. ILS 111.70 runway 23.", Advisory: advisory},
			{Name: "Ramat David ATIS", FreqMHz: 256.150, Voice: "shimmer", ICAO: "LLRD",
				Style: styleATISAccent("Israeli"),
				Lang: "Hebrew", // Israel
				// ILS is on 33, not 15, and the field has TACAN 84X / VOR 113.70
				// (DimOn Aerodrome Data 01 Feb 2026).
				TACAN: "TACAN 84X. VOR 113.7.", ILS: "ILS 111.10 runway 33.", Advisory: advisory},
			{Name: "King Hussein ATIS", FreqMHz: 255.550, Voice: "alloy", ICAO: "OJMF",
				Style: styleATISAccent("Jordanian Arabic"),
				Lang: "Arabic", // Jordan
				TACAN: "VORTAC 115.90, channel 106.", ILS: "ILS 111.70 runway 13.", Advisory: advisory},
			{Name: "Hatay ATIS", FreqMHz: 249.300, Voice: "echo", ICAO: "LTDA",
				Style: styleATISAccent("Turkish"),
				Lang: "Turkish", // Turkey
				TACAN: "VOR DME 112.05.", ILS: "ILS 108.90 runway 04. ILS 108.15 runway 22.", Advisory: advisory},
			{Name: "Gaziantep ATIS", FreqMHz: 249.400, Voice: "fable", ICAO: "LTAJ",
				Style: styleATISAccent("Turkish"),
				Lang: "Turkish", // Turkey
				TACAN: "VOR DME 116.70.", ILS: "ILS 109.10 runway 28.", Advisory: advisory},
			// British female read, a different voice from the Akrotiri tower's
			// (operator 2026-09-19): RAF Akrotiri is a UK Sovereign Base Area.
			{Name: "Akrotiri ATIS", FreqMHz: 249.500, Voice: "shimmer", ICAO: "LCRA",
				Style: styleATISBritish,
				Lang: "English", // UK Sovereign Base Area -- English only
				TACAN: "TACAN 107X.", ILS: "ILS 109.70 runway 28.", Advisory: advisory},
			{Name: "Paphos ATIS", FreqMHz: 249.000, Voice: "nova", ICAO: "LCPH",
				Style: styleATISAccent("Greek Cypriot"),
				Lang: "Greek", // Cyprus
				TACAN: "TACAN 79X.", ILS: "ILS 108.90 runway 29.", Advisory: advisory},
			// H4 has NO ILS, TACAN, VOR or NDB anywhere on the field -- both strings
			// are deliberately empty so the ATIS does not claim an aid that is not there.
			{Name: "H4 ATIS", FreqMHz: 240.850, Voice: "shimmer", ICAO: "OJHR",
				Style: styleATISAccent("Jordanian Arabic"),
				Lang: "Arabic", // Jordan
				Advisory: advisory},
			// DIVERT FIELDS, added 2026-09-19. Neither is on the card, so both ATIS
			// frequencies are ASSIGNED BY US -- pilots have no preset for either.
			{Name: "Bassel Al-Assad ATIS", FreqMHz: 249.600, Voice: "coral", ICAO: "OSLK",
				Style: styleATISAccent("Syrian Levantine Arabic"),
				Lang: "Arabic", // Syria
				// VOR/NDB and the ILS runway per DimOn Aerodrome Data (01 Feb 2026): the
				// field has parallels 17L/35R and 17R/35L, and the ILS is on 17R.
				TACAN: "VOR DME 114.80. NDB 414.", ILS: "ILS 109.10 runway 17 right.", Advisory: advisory},
			// Beirut per DimOn Aerodrome Data (01 Feb 2026): VOR/DME KAD 112.60, NDB 351 and
			// three ILS (16 110.10, 17 109.50, 03 110.70). The earlier "NDB only" reading came
			// from beacons.lua's display names and missed the KAD/IBB/BIL/IKK entries.
			{Name: "Beirut ATIS", FreqMHz: 249.700, Voice: "sage", ICAO: "OLBA",
				Style: styleATISAccent("Lebanese"),
				Lang: "Arabic", // Lebanon
				TACAN: "VOR DME 112.60. NDB 351.",
				ILS: "ILS 110.10 runway 16. ILS 109.50 runway 17. ILS 110.70 runway 03.", Advisory: advisory},
		}
	case "kola-foothold", "kolafoothold", "kola-fh", "kolafh":
		// Foothold Kola (operator 2026-11-14): Andoya, blue's home field, plus the four White Night
		// fields. Andoya is part of the Kola set now (Kola Training, 2026-11-14), so this is that set
		// without Evenes; start_atis_kola_foothold.bat narrows it further with --atis-stations.
		var fh, rest []*atisStation
		for _, st := range atisStationsForMap("kola") {
			switch st.ICAO {
			case "ENAN":
				fh = append(fh, st) // Andoya first, the Foothold tower order
			case "ENEV":
			default:
				rest = append(rest, st)
			}
		}
		return append(fh, rest...)
	case "kola", "ko", "kolapeninsula", "kola-peninsula", "arctic":
		// Operation WHITE NIGHT. English plus the field's own language (operator
		// 2026-10-09): Norwegian at the three Norwegian fields, Finnish at Rovaniemi.
		// ATIS frequencies are ASSIGNED BY US (tower minus two MHz) -- the squadron Kola
		// card has none. ILS and navaids are read from the DCS Kola beacons.lua.
		// ⚠ A localizer's `direction` in beacons.lua is the RECIPROCAL of the landing
		// course: Batumi's reads -54 (306) and serves runway 13, Senaki's -85 (275) and
		// serves 09. The first cut of this table read it as the landing course and put
		// every Kola ILS on the wrong end of its runway (fixed 2026-10-09, same day).
		// start_atis_kola.bat narrows this to the field in play with --atis-stations.
		return []*atisStation{
			{Name: "Bodo ATIS", FreqMHz: 249.150, Voice: "nova", ICAO: "ENBO",
				Style: styleATISAccent("Norwegian"),
				Lang:  "English", // operator 2026-11-19: English only, Norwegian accent
				TACAN: "TACAN 45X. VOR DME 117.55.", ILS: "ILS 110.30 runway 07. ILS 108.70 runway 25.", Advisory: advisory},
			// Kola Training (operator 2026-11-14): Andoya and Evenes with Bodo. Andoya beacons.lua: VOR/DME AND
			// 112.20, TACAN OYA 28, no ILS. Evenes: ILS 108.90 runway 17 (localizer at the 35 end), VOR/DME EVD
			// 117.35, TACAN 67X. ATIS is tower minus two MHz.
			{Name: "Andoya ATIS", FreqMHz: 248.600, Voice: "coral", ICAO: "ENAN",
				Style: styleATISAccent("Norwegian"),
				Lang:  "Norwegian", // Norway
				TACAN: "TACAN 28X. VOR DME 112.20.", Advisory: advisory},
			{Name: "Evenes ATIS", FreqMHz: 248.800, Voice: "fable", ICAO: "ENEV",
				Style: styleATISAccent("Norwegian"),
				Lang:  "Norwegian", // Norway
				TACAN: "TACAN 67X. VOR DME 117.35.", ILS: "ILS 108.90 runway 17.", Advisory: advisory},
			{Name: "Bardufoss ATIS", FreqMHz: 248.650, Voice: "shimmer", ICAO: "ENDU",
				Style: styleATISAccent("Norwegian"),
				Lang:  "Norwegian", // Norway
				TACAN: "VOR DME 114.20.", ILS: "ILS 108.70 runway 28.", Advisory: advisory},
			{Name: "Banak ATIS", FreqMHz: 248.550, Voice: "alloy", ICAO: "ENNA",
				Style: styleATISAccent("Norwegian"),
				Lang:  "Norwegian", // Norway
				TACAN: "TACAN 47X. VOR DME 114.40.", ILS: "ILS 108.30 runway 34.", Advisory: advisory},
			{Name: "Rovaniemi ATIS", FreqMHz: 248.950, Voice: "echo", ICAO: "EFRO",
				Style: styleATISAccent("Finnish"),
				Lang:  "Finnish", // Finland
				TACAN: "VOR DME 117.70.", ILS: "ILS 111.70 runway 21.", Advisory: advisory},
		}
	default: // Persian Gulf
		return []*atisStation{
			{Name: "Al Dhafra ATIS", FreqMHz: 248.200, Voice: "nova", ICAO: "OMAM",
				// ILS per DimOn Aerodrome Data 01 Feb 2026: in DCS only 13L/31R has a
				// localizer (109.10 on 13L, 111.10 on 31R) and neither has a glideslope.
				// Until 2026-09-19 this read 111.10 on 13L and 109.10 on 31L.
				TACAN: "TACAN 96X. VOR 114.9.",
				ILS:   "Localizer 109.10 runway 13 left. Localizer 111.10 runway 31 right. No glideslope.", Advisory: advisory},
			{Name: "Al Minhad ATIS", FreqMHz: 248.300, Voice: "shimmer", ICAO: "OMDM",
				TACAN: "TACAN 99X.", ILS: "ILS 110.70 runway 09. ILS 110.75 runway 27.", Advisory: advisory},
			{Name: "Liwa ATIS", FreqMHz: 248.550, Voice: "alloy", ICAO: "OMAB",
				TACAN: "TACAN 121X. VOR 117.4.", Advisory: advisory},
			// Al Ain has a VOR and no TACAN (DimOn Aerodrome Data 01 Feb 2026); the
			// "TACAN 79X" this used to read is Paphos's channel.
			{Name: "Al Ain ATIS", FreqMHz: 248.850, Voice: "echo", ICAO: "OMAL",
				TACAN: "VOR 112.6.", Advisory: advisory},
			{Name: "Kish ATIS", FreqMHz: 248.500, Voice: "fable", ICAO: "OIBK",
				TACAN: "TACAN 112X. VOR 117.4.", Advisory: advisory}, // DimOn Aerodrome Data 01 Feb 2026
		}
	}
}

// filterATISStations narrows a theatre ATIS set to the ICAOs named in a
// comma-separated list (--atis-stations). An empty list means "every station in
// the set", so the default behaviour of every existing theatre is unchanged.
//
// ⚠ THIS DELIBERATELY DOES NOT FAIL OPEN. FieldsForMap silently returns the
// Persian Gulf on a typo and that has cost debugging time before, so here an
// ICAO matching no station is a warn and a filter selecting nothing is fatal —
// a mistyped start script stops ATIS loudly instead of quietly putting all
// eight Syria stations back on the air.
func filterATISStations(stations []*atisStation, list string) []*atisStation {
	if strings.TrimSpace(list) == "" {
		return stations
	}
	wanted := map[string]bool{}
	for _, name := range strings.Split(list, ",") {
		if icao := strings.ToUpper(strings.TrimSpace(name)); icao != "" {
			wanted[icao] = false
		}
	}
	var kept []*atisStation
	for _, st := range stations {
		if _, ok := wanted[st.ICAO]; ok {
			wanted[st.ICAO] = true
			kept = append(kept, st)
		}
	}
	for icao, matched := range wanted {
		if !matched {
			log.Warn().Str("icao", icao).Msg("--atis-stations names an ICAO with no station in this theatre — ignored")
		}
	}
	if len(kept) == 0 {
		log.Fatal().Str("atis-stations", list).Msg("--atis-stations matched no station in this theatre — refusing to start")
	}
	return kept
}

// atisOnlyLoop runs the theatre's ATIS station set with static weather.
func atisOnlyLoop(ctx context.Context, srsAddr, apiKey, eamPassword string) {
	// Static weather from flags
	windDir  := flagStaticWindDir
	windKts  := flagStaticWindKts
	ceilFt   := flagStaticCeilFt
	altInHg  := flagStaticAltInHg

	if windDir < 0  { windDir = 102 }
	if ceilFt < 0   { ceilFt = 8202 }
	if altInHg <= 0 { altInHg = 29.88 }

	stations := filterATISStations(atisStationsForMap(flagMap), flagATISStations)
	applyATISFreqOverrides(stations)
	if stations = applyATISRoles(stations); len(stations) == 0 {
		log.Warn().Msg("every ATIS in this theatre is off on the Settings page - nothing to broadcast")
		return
	}

	var atcCtrl *controller.ATCController
	if windDir >= 0 {
		// Static weather mode (Training VM)
		atcCtrl = newStaticWeatherController(windDir, windKts, ceilFt, altInHg)
	} else {
		// Live weather mode (Dev VM) — use OMDM airfield controller
		atcCtrl = controller.NewATCController("ATIS", airfield.OMDM)
	}

	var wg sync.WaitGroup
	for i, station := range stations {
		s := station
		delay := 15 + i*37
		wg.Add(1)
		go func(st *atisStation, d int) {
			defer wg.Done()
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(d) * time.Second):
			}
			atisLoop(ctx, st, apiKey, eamPassword, srsAddr, atcCtrl, atisBroadcastIntervalSec(st, flagMap))
		}(s, delay)
	}
	log.Info().Int("stations", len(stations)).Str("srs", srsAddr).Msg("ATIS-only broadcaster started")
	wg.Wait()
}
