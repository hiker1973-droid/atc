// Package controller defines the ATC controller, intent parser, and conflict detection.
package controller

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/vsfg7/atc/pkg/composer"
	"github.com/vsfg7/atc/pkg/state"
	"github.com/vsfg7/atc/pkg/sun"
	"github.com/paulmach/orb"
	"github.com/rs/zerolog/log"
)

// squadronCallsignRe matches "<squadron> <modex>" for the squadrons normalizeCallsign
// canonicalizes. Used as a comma-less fallback in extractCallsign when Whisper
// drops every comma — better to scrape the canonical callsign out of the middle
// of the text than to enqueue an empty-string aircraft.
var squadronCallsignRe = regexp.MustCompile(`(?i)\b(Raider|Venom|Viper)\s+\d{1,4}\b`)

// Seen on Day / Foothold 2026-10-27 - 28:
//   - shipDigitRe: "Venom 0-2-0-2, ship F-16" is Whisper's "Venom 0-2-0,
//     2-ship F-16"; it was answered as Venom 0202.
//   - callsignThenTowerRe: "Venom 212, tower, Venom 212 airborne" (Bassel)
//     opens with the callsign and was dropped as not addressed.
//   - flightSizeLeadRe: a "callsign" that is really the flight size.
var (
	shipDigitRe         = regexp.MustCompile(`\b(\d-?\d-?\d)-?(\d),?\s+ship\b`)
	callsignThenTowerRe = regexp.MustCompile(`^\s*[a-z]{3,}[\s-]*\d[\d\s-]*,?\s+(?:tower|traffic)\b`)
	flightSizeLeadRe    = regexp.MustCompile(`(?i)^(?:a\s+)?(?:flight of\b|(?:two|three|four|five|six|[2-6])[\s-]?ship\b|(?:two|three|four|five|six|[2-6])\s+(?:f/?a?[\s-]?1[68]s?|hornets?|vipers?|jets)\b)`)
)

// ── Conflict thresholds ───────────────────────────────────────────────────────

const (
	// HoldShortRadiusNm — if any inbound is within this distance, hold departures.
	HoldShortRadiusNm = 20.0
	// GoAroundRadiusNm — if an inbound is within this distance and a departure
	// is rolling/cleared, issue a proactive go-around.
	GoAroundRadiusNm = 5.0
	// GoAroundCooldown — minimum gap between go-around transmissions to the
	// same callsign. Defends against the conflict-monitor re-firing after
	// state churn (Remove → GetOrCreate resets the per-aircraft GoAroundWarned
	// flag, so a controller-level debounce is the durable guard).
	GoAroundCooldown = 60 * time.Second
	// DepartureSpacingSec — minimum gap between successive takeoff clearances
	// on the same airfield. Prevents wake-turbulence / conflict cascades like
	// the 2026-05-26 Raider 032 + Raider 39 double-clear 23s apart that fed
	// into the Venom 211 inbound conflict. Pilot-triggered requests inside
	// the window get a HoldForSpacing response; the proactive monitor skips
	// silently and retries on the next tick.
	DepartureSpacingSec = 60 * time.Second
	// AutoReleaseDelayMin/Max — gap between the LUAW ack (TX1) and the
	// auto-issued ClearedForTakeoff (TX2) on the no-traffic holding-short path,
	// picked at random per departure. Gives the pilot time to taxi on and line
	// up before the clearance (was a flat 5 s until 2026-12-22).
	AutoReleaseDelayMin = 15 * time.Second
	AutoReleaseDelayMax = 20 * time.Second
	// MaxAnnouncedQueuePosition caps queue-position suffix at this rank.
	// Positions beyond will hear the ones ahead get cleared first, so
	// announcing 4+ adds chatter without value.
	MaxAnnouncedQueuePosition = 3
	// HoldShortValidationNm — radius around the active runway threshold
	// within which a pilot calling "holding short" is considered legit.
	// Used when --position-check is on. 0.5 nm covers typical taxiway
	// dispersion at UAE training fields without rejecting pilots stacked
	// behind another aircraft at the hold-short line.
	HoldShortValidationNm = 0.5
	// TrafficAdvisoryRadiusNm — report traffic to inbounds within this range.
	TrafficAdvisoryRadiusNm = 10.0
	// MonitorInterval is how often the background conflict monitor runs.
	MonitorInterval = 10 * time.Second
)

// ── Request types ─────────────────────────────────────────────────────────────

type RequestType int

const (
	RequestUnknown      RequestType = iota
	RequestInbound                  // "inbound" / "initial"
	RequestTakeoffClear             // "request takeoff" / "ready for departure"
	RequestTaxiClear                // "request taxi"
	RequestLandingClear             // "on final" / "request landing"
	RequestGoAround                 // "going around"
	RequestReadback                 // "wilco" / "roger" / "copy"
	RequestRadioCheck               // "radio check"
	RequestAltitude                 // "request altitude" / "altitude check"
	RequestClearTraffic             // "clear traffic" / "clear of traffic" (CTAF departure)
	RequestDistanceCheck            // "7 DME" / "cleared airspace" — post-departure handoff
	RequestHoldingShort             // "holding short runway XX" — at hold short point, ready to proceed
	RequestDistanceInitial          // "30 mile initial" / "10 mile initial" — inbound position report
	RequestOverhead                 // "overhead" / "initial" — overhead the field
	RequestDownwind                 // "downwind runway XX" — on the downwind leg
	RequestBase                     // "base runway XX" — turning base
	RequestTrafficInSight           // "traffic in sight" — pilot has visual on called traffic
	RequestNegativeContact          // "negative contact" — pilot cannot see called traffic
	RequestBreak                    // "break" — pilot commencing overhead break turn
	RequestStraightIn               // "straight in" / "ILS" / "approach" — IFR straight-in
	RequestRunwayVacated            // "runway vacated" / "clear of runway" — closes landing sequence
	RequestEmergency                // "mayday" / "pan pan" / "emergency" — priority handling
	RequestRadarCheck               // "radar check" — read back Tacview-derived angels/range/bearing
	RequestStartup                  // "request startup" / "ready for startup" — engine-start approval (Ground)
	RequestPushingCommand           // "pushing command" — pilot-initiated freq change to Command, courtesy ack
	RequestRolling                  // "rolling runway XX" — CTAF self-announced takeoff roll
	RequestSayAgain                 // "say again" — repeat the tower's last transmission to this callsign
	RequestWindCheck                // "wind check" / "say altimeter" — current wind and altimeter
	RequestHungOrdnance             // "hung ordnance" / "hung store" — straight in, dearm after landing
	RequestTouchdown                // "wheels down" / "touchdown" / "landed" — on the runway, not yet clear of it
	RequestSoulsFuel                // "one soul on board, fuel state zero" — the answer to the emergency ack (emergency.go)
	RequestSquawk                    // "request squawk" / "what squawk" - read the IFF roster code (squawk.go)
)

// ATCRequest is a parsed pilot transmission.
type ATCRequest struct {
	Callsign  string
	Airframe  string
	Type      RequestType
	FuelState float64
	Raw       string
	// Option is a touch and go / low approach / the option asked for in this
	// call (composer.Option* values); OptionNone means a full-stop landing.
	Option string
	// DistanceNm is the pilot-stated distance ("X miles inbound") or 0 if
	// none was given. Used by the inbound flow to choose between a far-out
	// "continue inbound" reply and a pattern-entry field-info reply.
	DistanceNm int
	// Origin is the SRS client the call came from ("" when unknown). One
	// radio is one aircraft (safety.go reconcileOrigin).
	Origin string
	// FlightSize is the jets in a multi-ship flight ("flight of three"; 0 =
	// not said) and Wingmen the ones named after the lead ("Raider 302").
	// See flight.go.
	FlightSize int
	Wingmen    []string
}

// ── Controller ────────────────────────────────────────────────────────────────

// TacviewContact holds full state for any aircraft seen in Tacview.
type TacviewContact struct {
	Callsign     string
	UnitName     string // ACMI Name= (e.g. "CVN_72", "LHA_Tarawa") — Callsign
	                    // may be the Group= label, which is shared by the whole
	                    // strike group and does not identify the hull.
	ObjType      string // ACMI Type= (e.g. "Sea+Watercraft+AircraftCarrier")
	Lon, Lat     float64
	AltFt        float64
	SpeedKts     float64
	HeadingDeg   float64
	// DCSHeadingDeg is DCS's own heading (the ACMI "Heading" field), off the
	// map grid's north, 0 when not sent. It is what DCS's BRC is said from:
	// ABE on 2026-10-21 had yaw 103.4 true, Heading 100 (its route in the
	// editor), and DCS calls BRC 093, not our 096 (operator).
	DCSHeadingDeg float64
	VertSpeedFpm float64  // positive = climbing
	UpdatedAt    time.Time
	// Detected intent
	// Ground movement (departure_line.go). DCS sends a jet's position only
	// when it changes, so UpdatedAt goes stale while a jet waits at the hold.
	FirstSeenAt time.Time
	MovedAt     time.Time // last time it left the anchor; zero = never moved
	Gone        bool      // Tacview removed the object
	anchor      orb.Point
	DetectedPhase string // "departing", "inbound", "holding", "taxiing", ""
	PhaseWarnedAt time.Time
}

// IntentMiss records a single transmission that fell through to RequestUnknown,
// i.e. a pilot call we transcribed but couldn't classify. Surfaced via the
// dashboard so silent fall-throughs are visible without grepping the log.
type IntentMiss struct {
	At       time.Time `json:"at"`
	Callsign string    `json:"callsign"`
	Raw      string    `json:"raw"`
}

const intentMissBufferSize = 50

// ATCController manages ATC for one airfield — state, conflict detection,
// clearance logic, and proactive monitoring.
type ATCController struct {
	mu sync.Mutex

	// mapGrid: see SetMapGrid. nil = true north.
	mapGrid func(a, b orb.Point) float64

	// rotationHeldLogged: the jet a held runway change was last logged for,
	// so the hold logs once (RotateRunwayIfDue ticks every minute).
	rotationHeldLogged string

	allPositions   map[string]*TacviewContact
	// playerAlias: compact callsign of a player whose Tacview jet carries someone else's stale pilot name -> that jet's
	// allPositions key; aliasKeys is the reverse (set by RefreshPlayerAliases, read by lookupContact).
	playerAlias map[string]string
	aliasKeys   map[string]string
	allPositionsMu sync.RWMutex

	airfieldCallsign   string
	airfieldState      *state.AirfieldState
	composer           *composer.ATCComposer
	stalePruneInterval time.Duration
	staleThreshold     time.Duration

	// transmitFn is set by the application layer to send text through TTS → SRS.
	// When nil, responses are logged only (useful for testing).
	transmitFn func(ctx context.Context, text string)

	// intentMisses keeps the last intentMissBufferSize unrecognized transmissions.
	// Total miss count is unbounded and tracked separately.
	intentMissMu    sync.Mutex
	intentMisses    []IntentMiss
	intentMissCount int64

	// missionTime is the in-sim time as reported by Tacview (ReferenceTime + #offset).
	// Zero until the first Tacview tick lands. Stored via atomic.Value so reads on
	// the dashboard hot path don't contend with the Tacview writer.
	missionTime atomic.Value // time.Time

	// sunAtCarrier makes IsNight use the carrier's Tacview position instead of
	// the role's airfield (Marshal/Deckboss/Paddles: on Kola the carrier sits
	// 200 nm north of Bodo, which shifts sunset by hours in winter).
	sunAtCarrier atomic.Bool

	// goAroundLastTx debounces go-around transmissions per callsign.
	goAroundMu     sync.Mutex
	goAroundLastTx map[string]time.Time

	// lastTx is the last transmission addressed to each callsign, for
	// "say again". See transmitTo in sayagain.go.
	lastTxMu sync.Mutex
	lastTx   map[string]lastTransmission

	// flights are the multi-ship flights by lead (flight.go).
	flightsMu sync.Mutex
	flights   map[string]*towerFlight

	// lastCarrierChoice remembers the last carrier callsign findCarrierContact
	// returned so we only log at info on transitions (each pilot call invokes
	// findCarrierContact; logging every match would spam under live ops).
	carrierChoiceMu   sync.Mutex
	lastCarrierChoice string

	// positionCheck enables the Tacview hold-short position gate. Default
	// false; set via SetPositionCheck (wired to --position-check CLI flag).
	// When off, isPilotAtHoldShort is not called and behavior is unchanged.
	positionCheck bool

	// Tacview-driven proactive calls (proactive.go), both off by default.
	// players is guarded by allPositionsMu; the other fields by mu.
	unknownTrafficCalls bool
	runwayVacateChase   bool
	players             map[string]bool
	unknownPrevDistNm   map[string]float64
	unknownWarnedAt     map[string]time.Time

	// Departure handoff call (proactive.go): the tower calls a departure at
	// the departure distance instead of waiting for its "seven DME" report.
	// Keyed by compactCallsign; guarded by mu.
	departureCalls   bool
	departureSignOff string
	departWatch      map[string]departWatch
	departHandedOff  map[string]time.Time
	// departureTransmitFn speaks as "<field> Departure" in its own voice;
	// nil = the tower's transmitFn.
	departureTransmitFn func(ctx context.Context, text string)

	// Comms report and traffic alerts (safety.go); guarded by mu.
	reportFn        func(CommsEvent)
	originCallsigns map[string]originSeen
	// lastNoCallsignReply limits the "say again with full callsign" reply to
	// a call with no callsign to one per radio per noCallsignReplyGap.
	lastNoCallsignReply map[string]time.Time
	trafficAlerts   bool
	// departureLine holds departures for traffic Tacview shows ahead
	// (departure_line.go); lastFeedAt is guarded by allPositionsMu.
	departureLine bool
	lastFeedAt    time.Time
	aiFlights     map[string]*aiFlight // ai_calls.go; guarded by mu, as is the rest here
	// when a player got near, the last startup call, departures given angels
	aiAudienceSince, aiStartupAt time.Time
	aiAngels                     int
	wake                         wakeMark // last heavy low by the field (wake.go); guarded by allPositionsMu
	aiRoutes                     map[string]AIRoute // first legs in the loaded mission, by unit name; players by playerRoute. Guarded by allPositionsMu
	releases                     map[string]sentText // last heading and angels given; guarded by mu
	playerRoute                  map[string]string // player -> key in aiRoutes; guarded by allPositionsMu

	trafficAlertAt  map[string]time.Time

	// Parking spots handed to landing traffic (parking.go); guarded by mu.
	// groundTransmitFn speaks them as groundName ("Senaki Ground") in the
	// Ground voice; nil = the tower says them.
	parking          map[string]parkingSlot
	parkingNext      int
	groundName       string
	groundTransmitFn func(ctx context.Context, text string)

	// squawkFn looks up the IFF roster for a radio (squawk.go); nil = off.
	squawkFn func(origin string) SquawkInfo
}

// NewATCController creates a controller for the given airfield.
func NewATCController(
	airfieldCallsign string,
	af *airfield.Airfield,
) *ATCController {
	allPos := make(map[string]*TacviewContact)
	c := &ATCController{
		allPositions: allPos,
		airfieldCallsign:   airfieldCallsign,
		airfieldState:      state.NewAirfieldState(af),
		composer:           composer.NewATCComposer(airfieldCallsign),
			stalePruneInterval: 2 * time.Minute,
		staleThreshold:     10 * time.Minute,
		goAroundLastTx:     make(map[string]time.Time),
	}
	// A multi-ship departure holds the next one longer (flight.go).
	c.airfieldState.DepartureExtra = c.flightDepartureExtra
	return c
}

// SetTransmitFn wires in the TTS→SRS pipeline callback.
func (c *ATCController) SetTransmitFn(fn func(ctx context.Context, text string)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.transmitFn = fn
}

// canIssueGoAround returns true if no go-around has been transmitted to this
// callsign within GoAroundCooldown. Belt-and-braces for the AircraftState
// GoAroundWarned flag, which is lost on Remove → GetOrCreate cycles.
func (c *ATCController) canIssueGoAround(callsign string) bool {
	c.goAroundMu.Lock()
	defer c.goAroundMu.Unlock()
	last, ok := c.goAroundLastTx[callsign]
	if !ok {
		return true
	}
	return time.Since(last) >= GoAroundCooldown
}

// recordGoAround stamps a go-around TX time for the callsign.
func (c *ATCController) recordGoAround(callsign string) {
	c.goAroundMu.Lock()
	defer c.goAroundMu.Unlock()
	c.goAroundLastTx[callsign] = time.Now()
}

// SetPositionCheck enables/disables the Tacview hold-short position gate.
// Wired to the --position-check CLI flag in cmd/atc/main.go.
func (c *ATCController) SetPositionCheck(enabled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.positionCheck = enabled
}

// isPilotAtHoldShort returns true if Tacview shows the caller within
// HoldShortValidationNm of the active runway's threshold. Fails open:
// returns true when Tacview has no contact for the callsign or when the
// airfield config has no matching runway designator, so a misconfiguration
// can't wedge the queue. Pilots without telemetry get the benefit of the
// doubt.
func (c *ATCController) isPilotAtHoldShort(callsign, runway string) bool {
	contact := c.lookupContact(callsign)
	if contact == nil {
		return true
	}
	threshold, ok := c.airfieldState.Airfield.ThresholdFor(runway)
	if !ok {
		return true
	}
	dist := haversineNm(orb.Point{contact.Lon, contact.Lat}, threshold)
	if dist <= HoldShortValidationNm {
		return true
	}
	log.Warn().
		Str("callsign", callsign).
		Str("runway", runway).
		Float64("distNm", dist).
		Msg("position check — pilot claims hold-short but Tacview shows them elsewhere")
	return false
}

// maybeAppendQueuePositionSuffix conditionally appends a position-in-line
// sentence to a hold response. Returns the response unchanged if the
// aircraft is first in queue, already been announced, beyond the cap, or
// the position can't be resolved. On success, sets AnnouncedQueuePos so
// subsequent retries don't re-announce.
func (c *ATCController) maybeAppendQueuePositionSuffix(
	response string,
	ac *state.AircraftState,
	s *state.AirfieldState,
) string {
	if ac == nil || ac.AnnouncedQueuePos {
		return response
	}
	pos := s.DeparturePosition(ac.Callsign)
	if pos < 2 || pos > MaxAnnouncedQueuePosition {
		return response
	}
	ahead := s.DepartureAheadOf(ac.Callsign)
	if ahead == "" {
		return response
	}
	ac.AnnouncedQueuePos = true
	return response + c.composer.QueuePositionSuffix(pos, ahead)
}

// Run starts the background weather, prune, and conflict-monitor loops.
// staggerSec adds an initial delay before the monitor loop starts — use this
// to prevent multiple tower instances from hitting Tacview simultaneously.
func (c *ATCController) Run(ctx context.Context) {
	go c.pruneLoop(ctx)
	go func() {
		// Stagger monitor start by airfield to spread Tacview load
		stagger := map[string]time.Duration{
			"OMDM": 0,
			"OMAM": 5 * time.Second,
			"OMAL": 10 * time.Second,
		}
		if delay, ok := stagger[c.airfieldState.Airfield.ICAO]; ok && delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		c.monitorLoop(ctx)
	}()
}

// SetActiveRunway overrides the wind-calculated active runway with the ATIS-reported one.
// This aligns our ATC with what ATIS is actually broadcasting.
func (c *ATCController) SetActiveRunway(designator string) {
	c.airfieldState.SetActiveRunway(designator)
	log.Info().
		Str("airfield", c.airfieldState.Airfield.ICAO).
		Str("runway", designator).
		Msg("active runway set from ATIS")
}

// DisableRunwayRotation turns off time-based runway rotation, reverting the
// active runway to wind-driven selection. Used by --runway-rotation=false.
func (c *ATCController) DisableRunwayRotation() {
	c.airfieldState.DisableRunwayRotation()
	log.Info().
		Str("airfield", c.airfieldState.Airfield.ICAO).
		Msg("runway rotation disabled — reverting to wind-driven selection")
}

// SetCalmRotation picks the runway by wall-clock rotation instead of wind
// whenever the wind is below kts (0 = off). See state.SetCalmRotation.
func (c *ATCController) SetCalmRotation(kts float64) {
	c.airfieldState.SetCalmRotation(kts)
	log.Info().
		Str("airfield", c.airfieldState.Airfield.ICAO).
		Float64("belowKts", kts).
		Str("runway", c.airfieldState.ActiveRunway).
		Msg("light-wind runway rotation on")
}

// RotateRunwayIfDue advances the rotation-driven active runway when its 4h
// slot has rolled. Logs the transition. No-op when rotation is disabled or
// the slot hasn't changed.
func (c *ATCController) RotateRunwayIfDue() {
	from, to, changed := c.airfieldState.RotateRunwayIfDue()
	if held := c.airfieldState.RotationHold(); held != c.rotationHeldLogged {
		c.rotationHeldLogged = held
		if held != "" {
			log.Info().Str("airfield", c.airfieldState.Airfield.ICAO).Str("runway", c.airfieldState.ActiveRunway).
				Str("waitingFor", held).Msg("runway rotation due - held while a jet is using the runway")
		}
	}
	if !changed {
		return
	}
	log.Info().
		Str("airfield", c.airfieldState.Airfield.ICAO).
		Str("from", from).
		Str("to", to).
		Msg("runway rotation slot rolled")
}

// UpdateFlightConditions passes ATIS-parsed weather into the airfield state.
func (c *ATCController) UpdateFlightConditions(ceilingFt, visNm float64, isNight bool) {
	c.airfieldState.UpdateFlightConditions(ceilingFt, visNm, isNight)
	mode := c.airfieldState.GetFlightMode()
	modeStr := "VFR"
	if mode == state.ModeIFR { modeStr = "Night" }
	if mode == state.ModeIFR   { modeStr = "IMC"   }
	log.Info().
		Str("airfield", c.airfieldState.Airfield.ICAO).
		Str("mode", modeStr).
		Float64("ceilingFt", ceilingFt).
		Float64("visNm", visNm).
		Bool("isNight", isNight).
		Msg("flight conditions updated from ATIS")
}

// UpdateWeather updates wind and altimeter for all managed airfields.
// windFromTrue is the true wind direction in degrees, windKts in knots,
// altimeterInHg in inches of mercury, visNm in nautical miles. If the new
// wind makes a different runway most-into-wind, the controller transmits a
// proactive wind-shift / runway-change announcement on the tower freq.
func (c *ATCController) UpdateWeather(windFromTrue, windKts, altimeterInHg, visNm float64) {
	prev := c.airfieldState.ActiveRunway
	c.airfieldState.UpdateWeather(windFromTrue, windKts, altimeterInHg, visNm)
	now := c.airfieldState.ActiveRunway
	log.Debug().
		Str("airfield", c.airfieldState.Airfield.ICAO).
		Str("activeRunway", now).
		Float64("windKts", windKts).
		Msg("weather updated — active runway set")
	if prev != "" && now != "" && prev != now {
		log.Info().
			Str("airfield", c.airfieldState.Airfield.ICAO).
			Str("from", prev).
			Str("to", now).
			Float64("windKts", windKts).
			Msg("wind shift — active runway changed, broadcasting to tower")
		text := c.composer.WindShift(now, c.airfieldState.WindFromMag, windKts)
		c.transmit(context.Background(), text)
	}
}

// UpdatePosition feeds a telemetry position update into the airfield state.
// Called by the application layer on every telemetry tick for every aircraft.
// position is [lon, lat]; altFt is altitude in feet MSL.
func (c *ATCController) UpdatePosition(callsign string, position orb.Point, altFt, speedKts float64) {
	c.airfieldState.UpdatePosition(callsign, position, altFt, speedKts)
}

// HandleRequest processes a parsed ATCRequest and transmits the appropriate response.
func (c *ATCController) HandleRequest(ctx context.Context, req *ATCRequest) {
	// Every reply leads with the callsign. Without one it went out as
	// ", Senaki Tower, runway zero niner is clear, welcome back" (DCS3
	// 2026-10-15 16:03:14), and an empty name also files the call under a
	// blank aircraft, so a departure's "clear active" read as a landing.
	c.mu.Lock()
	defer c.mu.Unlock()
	// "Senaki Tower, what squawk do you want me to get?" from a radio that has
	// already given its callsign is that jet.
	if req.Type == RequestSquawk && strings.TrimSpace(req.Callsign) == "" {
		if seen, ok := c.originCallsigns[req.Origin]; ok && req.Origin != "" && time.Since(seen.at) < originMemory {
			req.Callsign = seen.callsign
		}
	}
	if strings.TrimSpace(req.Callsign) == "" {
		log.Info().Str("text", req.Raw).Int("type", int(req.Type)).Msg("no callsign in call - not answered")
		if c.resolveNoCallsign(ctx, req) {
			return
		}
	}
	// A wingman's call is answered as his flight (flight.go); his radio is
	// not the lead's, so it is not reconciled as the same aircraft.
	if !c.noteFlight(req) {
		c.reconcileOrigin(req)
	}

	s := c.airfieldState
	wasTracked := s.Get(req.Callsign) != nil
	ac := s.GetOrCreate(req.Callsign)
	// Taken before the switch: the airborne cases remove the aircraft.
	jet := &departingJet{callsign: req.Callsign, raw: req.Raw,
		queued:       s.DeparturePosition(req.Callsign) > 0 || ac.HoldingShort,
		holdingShort: ac.HoldingShort,
		cleared:      ac.TakeoffCleared || ac.Phase == state.PhaseClearedTakeoff}
	var extra string // a safety call spoken before the reply
	ac.LastContact = time.Now()
	if req.Airframe != "" {
		ac.Airframe = req.Airframe
	}
	if req.FuelState > 0 {
		ac.FuelState = req.FuelState
	}

	var response string
	ground := false // a parking reply, spoken by Ground (parking.go)

	switch req.Type {

	case RequestInbound:
		seqNum := s.EnqueueLanding(ac)
		if s.FlightMode == state.ModeIFR {
			if seqNum > 1 {
				response = c.composer.StraightInSequenced(req.Callsign, s.ActiveRunway, s.AltimeterInHg, seqNum-1)
			} else {
				response = c.composer.StraightInApproved(req.Callsign, s.ActiveRunway, s.AltimeterInHg)
			}
		} else {
			response = c.sequencedArrivalResponse(req.Callsign, s, seqNum)
		}


	case RequestLandingClear:
		response = c.landingClearance(req, ac)


	case RequestStartup:
		response = c.composer.StartupApproval(req.Callsign, s.AltimeterInHg) + c.squawkSuffix(req, "startup")

	case RequestTaxiClear:
		if wantsParking(req.Raw) {
			// "request taxi to parking" after landing: not a departure.
			s.Remove(req.Callsign)
			ground = c.groundTransmitFn != nil
			if spots, names := c.flightParking(req.Callsign, time.Now()); spots != nil {
				response = c.composer.FlightParking(req.Callsign, c.groundSpeaker(), "", spots, names, s.Airfield.ParkingVia[s.ActiveRunway])
				break
			}
			response = c.composer.TaxiToParking(req.Callsign, c.groundSpeaker(), c.assignParking(req.Callsign, s.Airfield, time.Now()), s.Airfield.ParkingVia[s.ActiveRunway])
			break
		}
		s.EnqueueDeparture(ac)
		// Fields with a Ground position (Senaki) give the taxi route, as Ground.
		ground = c.groundTransmitFn != nil
		response = c.composer.TaxiClearance(req.Callsign, c.groundSpeaker(), s.ActiveRunway, s.AltimeterInHg, s.Airfield.TaxiVia[s.ActiveRunway]) + c.squawkSuffix(req, "taxi")

	case RequestTakeoffClear:
		response = c.handleTakeoffRequest(ctx, req.Callsign, ac, s)

	case RequestHoldingShort:
		// Pilot is at the hold short point — apply conflict check then either
		// clear them onto the runway or hold with traffic advisory.
		s.EnqueueDeparture(ac)
		response = c.handleHoldingShortRequest(ctx, req.Callsign, ac, s)

	case RequestDistanceInitial:
		seqNum := s.EnqueueLanding(ac)
		// Far-out caller (>15 NM) gets a "continue inbound" reply with a
		// later report point. Closer callers fall through to the existing
		// field-info / sequence flow. In IFR mode, route everyone through
		// the IMC-distance straight-in redirect instead.
		switch {
		case s.FlightMode == state.ModeIFR:
			response = c.composer.IMCDistanceInitialAck(req.Callsign, req.DistanceNm, s.ActiveRunway, s.AltimeterInHg, seqNum-1)
		case req.DistanceNm > 15:
			response = c.composer.ContinueInbound(req.Callsign, s.ActiveRunway, req.DistanceNm, seqNum)
		default:
			response = c.sequencedArrivalResponse(req.Callsign, s, seqNum)
		}


	case RequestOverhead:
		if s.FlightMode == state.ModeIFR {
			s.EnqueueLanding(ac)
			response = c.composer.RedirectToStraightIn(req.Callsign, s.ActiveRunway, s.AltimeterInHg)
		} else {
			seqNum := s.EnqueueLanding(ac)
			brk := s.Airfield.BreakDirections[s.ActiveRunway]
			response = c.composer.OverheadAck(req.Callsign, s.ActiveRunway, brk, seqNum-1)
		}


	case RequestDownwind:
		// Auto-enqueue if pilot reported downwind without prior inbound call —
		// otherwise SequenceNumber stays 0 and the math underflows ("number zero").
		if ac := s.Get(req.Callsign); ac == nil || ac.SequenceNumber == 0 {
			s.EnqueueLanding(ac)
		}
		seqNum := 0
		if ac := s.Get(req.Callsign); ac != nil { seqNum = ac.SequenceNumber - 1 }
		response = c.composer.DownwindAck(req.Callsign, s.ActiveRunway, seqNum)


	case RequestBase:
		// Same auto-enqueue guard as downwind.
		if ac := s.Get(req.Callsign); ac == nil || ac.SequenceNumber == 0 {
			s.EnqueueLanding(ac)
		}
		// Base is the conventional place for the wheels-down check, so it
		// fires here and the later landing clearance stays clean.
		if ac := s.Get(req.Callsign); ac != nil && ac.SequenceNumber > 1 {
			response = c.composer.BaseAck(req.Callsign, s.ActiveRunway, ac.SequenceNumber, c.oweWheelsCheck(ac, req.Raw))
		} else {
			response = c.landingClearance(req, s.Get(req.Callsign))
		}

	case RequestTrafficInSight:
		return // basic mode — not active

	case RequestBreak:
		// Auto-enqueue if pilot called break without prior inbound — fixes the
		// "number zero" off-by-one (SequenceNumber 0 → seqNum -1 → numberWord(0)).
		if ac := s.Get(req.Callsign); ac == nil || ac.SequenceNumber == 0 {
			s.EnqueueLanding(ac)
		}
		if s.FlightMode == state.ModeIFR {
			response = c.composer.RedirectToStraightIn(req.Callsign, s.ActiveRunway, s.AltimeterInHg)
		} else {
			seqNum := 0
			if ac := s.Get(req.Callsign); ac != nil { seqNum = ac.SequenceNumber - 1 }
			response = c.composer.BreakAck(req.Callsign, s.ActiveRunway, seqNum)
		}


	case RequestStraightIn:
		s.EnqueueLanding(ac)
		response = c.composer.StraightInApproved(req.Callsign, s.ActiveRunway, s.AltimeterInHg)

	case RequestTouchdown:
		// On the runway, not clear of it yet: ask for the clear call, and stop
		// the automatic "report clear" chase from asking a second time.
		ac.RunwayChased = true
		response = c.composer.TouchdownAck(req.Callsign, s.ActiveRunway)

	case RequestRunwayVacated:
		// "Clear the active (09)" is also what some pilots say once airborne
		// (operator 2026-10-15, last night's logs). From a departure it is the
		// airborne call and gets the departure release, not "roger, clear".
		if c.isDepartureCall(ac) {
			extra = c.departedWithoutClearance(jet)
			c.watchDeparture(req.Callsign)
			s.Remove(req.Callsign)
			response = c.departureRelease(req.Callsign, s)
			break
		}
		if ac.LandingClearedAt.IsZero() {
			why := "never called the tower before landing"
			if wasTracked {
				why = "was in the pattern but never cleared to land (no base or final call)"
			}
			c.report(CommsEvent{Kind: EventLandedNoClear, Callsign: req.Callsign,
				Detail: "called clear of the runway without a landing clearance: " + why, Text: req.Raw})
		}
		s.Remove(req.Callsign)
		if spots, names := c.flightParking(req.Callsign, time.Now()); spots != nil {
			ground = c.groundTransmitFn != nil
			response = c.composer.FlightParking(req.Callsign, c.groundSpeaker(), s.ActiveRunway, spots, names, s.Airfield.ParkingVia[s.ActiveRunway])
		} else if spot := c.assignParking(req.Callsign, s.Airfield, time.Now()); spot != 0 {
			ground = c.groundTransmitFn != nil
			response = c.composer.RunwayVacatedParking(req.Callsign, c.groundSpeaker(), s.ActiveRunway, spot, s.Airfield.ParkingVia[s.ActiveRunway])
		} else {
			response = c.composer.RunwayVacated(req.Callsign, s.ActiveRunway)
		}


	case RequestEmergency:
		// Emergency — clear the pattern, priority landing clearance.
		// Remove all other aircraft from cleared-to-land state; they hold.
		// The pilot's runway, if he names one: in an emergency he picks it
		// (emergency.go).
		ac.Phase = state.PhaseInbound
		ac.Emergency = true
		if rwy := requestedRunway(s.Airfield, strings.ToLower(req.Raw)); rwy != "" {
			ac.EmergencyRunway = rwy
		}
		response = c.composer.EmergencyAck(
			req.Callsign, c.runwayFor(ac), s.WindFromMag, s.WindKts, s.AltimeterInHg,
		) + c.emergencySquawk(req)

	case RequestSoulsFuel:
		response = c.emergencyDetails(req, ac)

	case RequestSquawk:
		response = c.squawkReply(req)

	case RequestNegativeContact:
		return // basic mode — not active

	case RequestDistanceCheck:
		// Pilot called their departure distance — issue handoff to command,
		// or just "copy" when the tower already called it (proactive.go).
		s.Remove(req.Callsign)
		if c.departureAlreadyHandedOff(req.Callsign) {
			c.transmitDepartureTo(ctx, req.Callsign, c.composer.DepartureCopy(req.Callsign))
			return
		}
		response = c.composer.HandoffToCommand(
			req.Callsign,
			s.Airfield.HandoffCallsign,
			s.Airfield.HandoffFreqMHz,
			s.Airfield.HandoffPreset,
		)

	case RequestClearTraffic:
		// Pilot called clear of traffic (CTAF departure) — issue departure release and remove from tracking.
		if onGround, rolling := c.departingOnGround(req); onGround && (jet.cleared || jet.queued) {
			log.Info().Str("callsign", req.Callsign).Str("text", req.Raw).Bool("cleared", jet.cleared).Bool("rolling", rolling).
				Msg("departing call from the ground - heading waits for the airborne call")
			if jet.cleared || rolling {
				return
			}
			// Never cleared, so this is his request.
			response = c.handleTakeoffRequest(ctx, req.Callsign, ac, s)
			break
		}
		extra = c.departedWithoutClearance(jet)
		c.watchDeparture(req.Callsign)
		s.Remove(req.Callsign)
		response = c.departureRelease(req.Callsign, s)

	case RequestGoAround:
		response = c.composer.GoAround(req.Callsign, s.ActiveRunway)


	case RequestAltitude:
		return // basic mode — not active

	case RequestRadarCheck:
		c.allPositionsMu.RLock()
		contact := c.lookupContact(req.Callsign)
		var lon, lat, altFt float64
		hasContact := false
		if contact != nil && !contact.UpdatedAt.IsZero() {
			lon, lat, altFt = contact.Lon, contact.Lat, contact.AltFt
			hasContact = true
		}
		// Diagnostic dump on miss: list every callsign Tacview is reporting so
		// we can see exactly what DCS is exporting vs what the pilot said.
		var known []string
		if !hasContact {
			for cs := range c.allPositions {
				known = append(known, cs)
			}
		}
		c.allPositionsMu.RUnlock()
		if !hasContact {
			log.Warn().
				Str("askedFor", req.Callsign).
				Int("knownCount", len(known)).
				Strs("knownCallsigns", known).
				Msg("radar check miss — Tacview callsign mismatch")
			response = c.composer.RadarCheckNoContact(req.Callsign)
			break
		}
		fieldCenter := s.Airfield.Center
		aircraftPt := orb.Point{lon, lat}
		distNm := int(math.Round(haversineNm(aircraftPt, fieldCenter)))
		bearingDeg := int(math.Round(c.ToMagnetic(c.mapBearing(fieldCenter, aircraftPt))))
		bearingDeg = ((bearingDeg % 360) + 360) % 360
		angels := int(math.Round(altFt / 1000.0))
		if angels < 0 {
			angels = 0
		}
		response = c.composer.RadarCheck(req.Callsign, angels, distNm, bearingDeg)

	case RequestRadioCheck:
		response = c.composer.RadioCheck(req.Callsign)

	case RequestPushingCommand:
		s.Remove(req.Callsign)
		response = c.composer.PushingCommandAck(req.Callsign)

	case RequestRolling:
		// Self-announced takeoff roll — the jet is already on the runway, so a
		// takeoff clearance or hold-short would be moot. Unlike "departing" it
		// stays tracked (the go-around monitor still needs to see a rolling
		// departure) and it stamps the departure time, so the spacing gate
		// holds the next jet behind it. The 7 DME call removes it as usual.
		ac.TakeoffCleared = true // stop a pending LUAW auto-release clearing a rolling jet
		if s.ClearForTakeoff(req.Callsign) == nil {
			s.EnqueueDeparture(ac)
			s.ClearForTakeoff(req.Callsign)
		}
		response = c.composer.DepartureRelease(
			req.Callsign,
			s.Airfield.DepartureDistNm,
			s.Airfield.DepartureAngels,
		)

	case RequestReadback:
		return // Silent acknowledge

	case RequestSayAgain:
		// Repeat verbatim and without re-recording, so a second "say again"
		// still gets the original rather than an ever-older copy of itself.
		if last, ok := c.lastTransmissionTo(req.Callsign); ok {
			c.transmit(ctx, last)
			return
		}
		response = c.composer.SayAgainNothingOnFile(req.Callsign)

	case RequestWindCheck:
		response = c.composer.WindCheck(req.Callsign, s.ActiveRunway, s.WindFromMag, s.WindKts, s.AltimeterInHg)

	case RequestHungOrdnance:
		// Sequenced like any arrival, but always straight in: no overhead
		// break across the field with a live store aboard.
		s.EnqueueLanding(ac)
		response = c.composer.HungOrdnanceAck(req.Callsign, s.ActiveRunway, s.WindFromMag, s.WindKts, s.AltimeterInHg)

	default:
		if c.isBareAck(req) {
			log.Info().Str("callsign", req.Callsign).Str("text", req.Raw).Msg("callsign only, just after the tower spoke to it - taken as a readback")
			return
		}
		c.recordIntentMiss(req.Callsign, req.Raw)
		c.report(CommsEvent{Kind: EventNotUnderstood, Callsign: req.Callsign,
			Detail: "call not understood - asked to say again", Text: req.Raw})
		response = c.composer.UnableToUnderstand(req.Callsign)
	}

	if extra != "" {
		c.transmitTo(ctx, req.Callsign, extra)
	}
	if response != "" && ground {
		c.transmitGroundTo(ctx, req.Callsign, response)
	} else if response != "" {
		c.transmitTo(ctx, req.Callsign, response)
	}
}

// landingClearance is the final landing clearance for ac: "cleared to land",
// or the touch and go / low approach / option the pilot asked for in req.
// Calls oweWheelsCheck exactly once — it marks the check as issued.
func (c *ATCController) landingClearance(req *ATCRequest, ac *state.AircraftState) string {
	s := c.airfieldState
	if ac != nil {
		// Arms the runway-vacate chase afresh for this landing (proactive.go).
		ac.LandingClearedAt = time.Now()
		ac.GroundSlowSince = time.Time{}
		ac.RunwayChased = false
	}
	if ac != nil && ac.Emergency { // "on final runway 09" from an emergency jet
		if rwy := requestedRunway(s.Airfield, strings.ToLower(req.Raw)); rwy != "" {
			ac.EmergencyRunway = rwy
		}
	}
	rwy := c.runwayFor(ac)
	wheels := c.oweWheelsCheck(ac, req.Raw)
	if req.Option != composer.OptionNone {
		return c.withWake(req.Callsign, c.composer.OptionClearance(req.Callsign, rwy, s.WindFromMag, s.WindKts, req.Option, wheels))
	}
	return c.withWake(req.Callsign, c.composer.ClearedToLand(req.Callsign, rwy, s.WindFromMag, s.WindKts, wheels))
}

// handleTakeoffRequest applies conflict detection before issuing a takeoff clearance.
// Returns the clearance or hold-short instruction as a string.
func (c *ATCController) handleTakeoffRequest(
	ctx context.Context,
	callsign string,
	ac *state.AircraftState,
	s *state.AirfieldState,
) string {
	// A held jet is released by checkConflicts, which only releases aircraft
	// flagged HoldingShort. Without the flag a departure held for traffic or
	// spacing waited for a second call that nothing asked the pilot to make.
	s.MarkHoldingShort(ac)

	// Already cleared (the LUAW auto-release, or an earlier call): say the
	// clearance again. The spacing gate below counts from this jet's own
	// clearance, so it held Venom 021 at Senaki with "departure spacing zero
	// seconds" a minute after clearing it (Day 2026-10-16 21:52).
	if ac.TakeoffCleared || ac.Phase == state.PhaseClearedTakeoff {
		log.Info().Str("callsign", callsign).Msg("takeoff request from a jet already cleared — clearance repeated")
		return c.withWake(callsign, c.composer.ClearedForTakeoff(
			callsign, s.ActiveRunway, s.WindFromMag, s.WindKts, s.LandingQueueLen(), len(s.ActiveDepartures()),
		))
	}

	// Check for inbounds within the hold-short radius.
	inbounds := s.InboundsWithinNm(HoldShortRadiusNm)

	if len(inbounds) > 0 {
		// Conflict — hold short and report the traffic.
		closest := inbounds[0]
		log.Info().
			Str("departure", callsign).
			Str("conflict", closest.Aircraft.Callsign).
			Float64("distNm", closest.DistanceNm).
			Msg("departure held short — inbound traffic within hold-short radius")

		s.EnqueueDeparture(ac)
		response := c.composer.HoldShortTraffic(
			callsign,
			s.ActiveRunway,
			closest.Aircraft.Callsign,
			closest.DistanceNm,
		)
		return c.maybeAppendQueuePositionSuffix(response, ac, s)
	}

	// Traffic Tacview shows on the runway or ahead in the line, AI included.
	if response := c.holdForDepartureLine(callsign, ac, s); response != "" {
		return response
	}

	// Departure-spacing gate — hold this one if a takeoff was cleared less
	// than DepartureSpacingSec ago. Aircraft stays enqueued so the proactive
	// monitor can clear them once the window expires.
	if elapsed := s.TimeSinceLastDeparture(); elapsed < DepartureSpacingSec {
		s.EnqueueDeparture(ac) // idempotent
		secsLeft := int(math.Ceil((DepartureSpacingSec - elapsed).Seconds()))
		log.Info().
			Str("callsign", callsign).
			Int("secondsLeft", secsLeft).
			Msg("departure held — spacing window")
		response := c.composer.HoldForSpacing(callsign, s.ActiveRunway, secsLeft)
		return c.maybeAppendQueuePositionSuffix(response, ac, s)
	}

	// Another jet is lined up on the runway waiting for its release.
	if response := c.holdForLinedUp(callsign, ac, s); response != "" {
		return response
	}

	// No conflict — clear for takeoff. If this is the first call and the
	// aircraft was never in the departure queue, enqueue then immediately
	// clear: an empty runway with no inbound conflict means no reason to
	// make them hold short.
	trafficOnFinal := s.LandingQueueLen()
	if s.ClearForTakeoff(callsign) == nil {
		s.EnqueueDeparture(ac)
		s.ClearForTakeoff(callsign)
	}
	return c.withWake(callsign, c.composer.ClearedForTakeoff(
		callsign, s.ActiveRunway, s.WindFromMag, s.WindKts, trafficOnFinal, len(s.ActiveDepartures()),
	))
}

// LineUpWaitRadiusNm — inbound within this distance: enter runway but wait, do not take off.
const LineUpWaitRadiusNm = 15.0

// handleHoldingShortRequest checks for conflicts and issues one of three responses:
//   - Inbound < LineUpWaitRadiusNm  → hold short with traffic advisory
//   - Inbound LineUpWait–HoldShort  → line up and wait (enter runway, hold position)
//   - No inbound conflict           → proceed to runway, cleared for takeoff
func (c *ATCController) handleHoldingShortRequest(
	ctx context.Context,
	callsign string,
	ac *state.AircraftState,
	s *state.AirfieldState,
) string {
	// Tacview hold-short position gate (off by default; --position-check).
	// If on and the pilot doesn't appear at the runway threshold, ask them
	// to verify position rather than enqueuing — avoids clearing pilots who
	// claim hold-short while still on a distant taxiway.
	if c.positionCheck && !c.isPilotAtHoldShort(callsign, s.ActiveRunway) {
		return c.composer.VerifyHoldShortPosition(callsign, s.ActiveRunway)
	}

	// Flag for checkConflicts' departure release on every path below, as in
	// handleTakeoffRequest: held for traffic or spacing, the jet is cleared
	// once that passes.
	s.MarkHoldingShort(ac)

	inbounds := s.InboundsWithinNm(HoldShortRadiusNm)

	if len(inbounds) > 0 {
		closest := inbounds[0]

		if closest.DistanceNm <= LineUpWaitRadiusNm {
			// Too close — hold short entirely.
			log.Info().
				Str("departure", callsign).
				Str("conflict", closest.Aircraft.Callsign).
				Float64("distNm", closest.DistanceNm).
				Msg("holding short — inbound within hold-short radius")
			response := c.composer.HoldShortTraffic(
				callsign, s.ActiveRunway,
				closest.Aircraft.Callsign, closest.DistanceNm,
			)
			return c.maybeAppendQueuePositionSuffix(response, ac, s)
		}

		// Inbound is between LineUpWaitRadiusNm and HoldShortRadiusNm —
		// safe to enter the runway, not safe to take off yet.
		log.Info().
			Str("departure", callsign).
			Str("conflict", closest.Aircraft.Callsign).
			Float64("distNm", closest.DistanceNm).
			Msg("line up and wait — inbound in outer zone")
		s.EnqueueDeparture(ac)
		response := c.composer.LineUpAndWait(
			callsign, s.ActiveRunway,
			closest.Aircraft.Callsign, closest.DistanceNm,
		)
		return c.maybeAppendQueuePositionSuffix(response, ac, s)
	}

	// Traffic on the runway or ahead in the line, as in handleTakeoffRequest.
	if response := c.holdForDepartureLine(callsign, ac, s); response != "" {
		return response
	}

	// Departure-spacing gate — same as handleTakeoffRequest. This is the
	// path that fired yesterday's 19:30:44 / 19:31:07 double-clear (23s
	// apart) which then cascaded into the Venom 211 go-around storm.
	if elapsed := s.TimeSinceLastDeparture(); elapsed < DepartureSpacingSec {
		secsLeft := int(math.Ceil((DepartureSpacingSec - elapsed).Seconds()))
		log.Info().
			Str("callsign", callsign).
			Int("secondsLeft", secsLeft).
			Msg("holding short — departure spacing window")
		response := c.composer.HoldForSpacing(callsign, s.ActiveRunway, secsLeft)
		return c.maybeAppendQueuePositionSuffix(response, ac, s)
	}

	// Another jet is lined up on the runway waiting for its release.
	if response := c.holdForLinedUp(callsign, ac, s); response != "" {
		return response
	}

	// No conflict — two-stage flow. TX1 is LUAW; scheduleAutoRelease fires
	// ClearedForTakeoff (TX2) after autoReleaseDelay with re-checked conditions
	// (no new inbound conflict, spacing window honored, still queue head). The
	// HoldingShort flag opens the existing proactive departure-release path as
	// a fallback if the goroutine is cancelled mid-sleep; the AutoReleaseAt
	// time-gate in checkConflicts prevents that path from firing inside the
	// LUAW gap.
	s.EnqueueDeparture(ac)
	delay := autoReleaseDelay()
	ac.AutoReleaseAt = time.Now().Add(delay)
	log.Info().Str("callsign", callsign).Dur("delay", delay).Msg("LUAW issued — auto-release armed")
	go c.scheduleAutoRelease(ctx, callsign, delay)
	return c.composer.HoldShortLineUpAndWait(callsign, s.ActiveRunway)
}

// autoReleaseDelay picks the LUAW-to-clearance gap for one departure.
func autoReleaseDelay() time.Duration {
	return AutoReleaseDelayMin + rand.N(AutoReleaseDelayMax-AutoReleaseDelayMin+1)
}

// holdForLinedUp holds callsign short while another jet sits on the runway in
// its LUAW gap, quoting that jet's release plus the departure spacing. Returns
// "" when nobody is lined up. checkConflicts releases the held jet later.
func (c *ATCController) holdForLinedUp(callsign string, ac *state.AircraftState, s *state.AirfieldState) string {
	other := s.LinedUpDeparture(callsign, time.Now())
	if other == nil {
		return ""
	}
	s.EnqueueDeparture(ac) // idempotent
	secsLeft := int(math.Ceil((time.Until(other.AutoReleaseAt) + DepartureSpacingSec).Seconds()))
	log.Info().
		Str("callsign", callsign).
		Str("linedUp", other.Callsign).
		Int("secondsLeft", secsLeft).
		Msg("departure held — another jet lined up and waiting")
	return c.maybeAppendQueuePositionSuffix(c.composer.HoldForSpacing(callsign, s.ActiveRunway, secsLeft), ac, s)
}

// scheduleAutoRelease waits out the delay and then issues ClearedForTakeoff
// to the named callsign if conditions still permit. Called as a goroutine from
// handleHoldingShortRequest's no-traffic path. Skips silently when the aircraft
// has gone, was already cleared by another path, has a new inbound conflict,
// is inside the departure-spacing window, or is no longer at the queue head —
// the proactive monitor takes over from there.
func (c *ATCController) scheduleAutoRelease(ctx context.Context, callsign string, delay time.Duration) {
	select {
	case <-ctx.Done():
		// Expected only on process shutdown — ctx is the long-lived srsLoop
		// context, not a per-request one. Logged so a short-ctx regression
		// (which would silently kill every auto-release) is visible.
		log.Info().Str("callsign", callsign).Msg("auto-release skipped — context cancelled during LUAW wait")
		return
	case <-time.After(delay):
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.airfieldState
	ac := s.Get(callsign)
	// Each early return below is logged: the two-stage LUAW's TX2 silently
	// failing to fire (2026-07-01 Raider 311) was undiagnosable because these
	// were bare returns. Reasons are mutually exclusive, so exactly one fires
	// per skipped release.
	if ac == nil {
		log.Info().Str("callsign", callsign).Msg("auto-release skipped — aircraft no longer tracked")
		return
	}
	if ac.TakeoffCleared {
		log.Info().Str("callsign", callsign).Msg("auto-release skipped — already cleared by another path")
		return
	}
	if elapsed := s.TimeSinceLastDeparture(); elapsed < DepartureSpacingSec {
		log.Info().Str("callsign", callsign).Dur("sinceLastDeparture", elapsed).Msg("auto-release skipped — inside departure-spacing window")
		return
	}
	if inbounds := s.InboundsWithinNm(HoldShortRadiusNm); len(inbounds) > 0 {
		log.Info().Str("callsign", callsign).Int("inbounds", len(inbounds)).Msg("auto-release skipped — inbound traffic within hold-short radius")
		return
	}
	if ahead := c.departureLineAhead(callsign, s); len(ahead) > 0 {
		log.Info().Str("callsign", callsign).Str("traffic", ahead[0].callsign).Msg("auto-release skipped — traffic on the runway or ahead in line")
		return
	}
	// The first jet waiting at the runway goes, not the queue head: a head
	// that was only cleared to taxi (or a phantom from a misheard callsign)
	// held Venom 201 at Senaki until it left without a clearance (2026-10-15).
	if next := s.NextReadyDeparture(); next == nil || next.Callsign != callsign {
		queueHead := "<nil>"
		if next != nil {
			queueHead = next.Callsign
		}
		log.Info().Str("callsign", callsign).Str("queueHead", queueHead).Msg("auto-release skipped — not first ready at the runway")
		return
	}
	ac.TakeoffCleared = true
	cleared := s.ClearForTakeoff(callsign)
	if cleared == nil {
		// Should be unreachable — we just confirmed callsign is the queue head.
		// If it fires, EnqueueDeparture/ClearForTakeoff disagree on the callsign
		// key (the prime suspect for the Raider 311 stall).
		log.Warn().Str("callsign", callsign).Msg("auto-release skipped — ClearForTakeoff found no matching queue entry")
		return
	}
	trafficOnFinal := s.LandingQueueLen()
	response := c.withWake(callsign, c.composer.ClearedForTakeoff(
		callsign, s.ActiveRunway, s.WindFromMag, s.WindKts,
		trafficOnFinal, len(s.ActiveDepartures()),
	))
	log.Info().
		Str("callsign", callsign).
		Str("runway", s.ActiveRunway).
		Msg("auto-release after LUAW")
	c.transmitTo(ctx, callsign, response)
}

// monitorLoop runs on MonitorInterval and issues proactive calls:
//   - Go-around warning when an inbound is within GoAroundRadiusNm and a
//     departure is cleared/rolling.
//   - Traffic advisories to inbounds approaching each other within
//     TrafficAdvisoryRadiusNm.
func (c *ATCController) monitorLoop(ctx context.Context) {
	ticker := time.NewTicker(MonitorInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.checkConflicts(ctx)
		}
	}
}

// SpeedLimitKts is the maximum airspeed within SpeedLimitNm of the field.
const SpeedLimitKts = 350.0
const SpeedLimitNm  = 10.0
const SpeedCooldown = 60 * time.Second

// checkConflicts scans the current airfield state for safety-critical situations
// and issues proactive ATC calls where needed.
func (c *ATCController) checkConflicts(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()

	s := c.airfieldState

	// ── Tacview phase detection ─────────────────────────────────────────────────
	// Auto-detect aircraft intent from Tacview data and update ATC state
	c.allPositionsMu.Lock()
	for _, contact := range c.allPositions {
		if time.Since(contact.UpdatedAt) > 15*time.Second {
			continue
		}
		phase := detectAircraftPhase(contact, s.Airfield.Center, float64(s.Airfield.ElevationFt))
		if phase == contact.DetectedPhase {
			continue
		}
		contact.DetectedPhase = phase
		dist := haversineNm(orb.Point{contact.Lon, contact.Lat}, s.Airfield.Center)
		log.Debug().
			Str("callsign", contact.Callsign).
			Str("phase", phase).
			Float64("distNm", dist).
			Float64("altFt", contact.AltFt).
			Float64("speedKts", contact.SpeedKts).
			Float64("vsFpm", contact.VertSpeedFpm).
			Msg("Tacview: aircraft phase detected")
	}
	c.allPositionsMu.Unlock()

	// ── Speed check ───────────────────────────────────────────────────────────
	// Check ALL Tacview-tracked aircraft, not just those who've called in
	c.allPositionsMu.RLock()
	var speedWarnings []string
	for _, contact := range c.allPositions {
		if time.Since(contact.UpdatedAt) > 30*time.Second {
			continue // stale data
		}
		if contact.SpeedKts <= SpeedLimitKts {
			continue
		}
		// Check distance to field
		pt := orb.Point{contact.Lon, contact.Lat}
		dist := haversineNm(pt, s.Airfield.Center)
		if dist > SpeedLimitNm {
			continue
		}
		speedWarnings = append(speedWarnings, contact.Callsign)
	}
	c.allPositionsMu.RUnlock()
	for _, cs := range speedWarnings {
		real := s.GetOrCreate(cs)
		if real.SpeedWarned && time.Since(real.SpeedWarnedAt) < SpeedCooldown {
			continue
		}
		real.SpeedWarned = true
		real.SpeedWarnedAt = time.Now()
		log.Warn().Str("callsign", cs).Msg("speed limit exceeded — issuing warning")
		c.transmitTo(ctx, cs, c.composer.SpeedWarning(cs))
	}

	// ── Go-around check ───────────────────────────────────────────────────────
	// If any inbound is within GoAroundRadiusNm AND there is a departure
	// currently cleared/rolling, issue a go-around to the inbound.
	closeFinals := s.InboundsWithinNm(GoAroundRadiusNm)
	departures := s.ActiveDepartures()

	if len(closeFinals) > 0 && len(departures) > 0 {
		for _, result := range closeFinals {
			ac := result.Aircraft
			if ac.GoAroundWarned {
				continue // Already issued — don't repeat
			}
			if !c.canIssueGoAround(ac.Callsign) {
				continue // Controller-level debounce: same callsign warned recently
			}
			departure := departures[0]
			log.Warn().
				Str("inbound", ac.Callsign).
				Float64("distNm", result.DistanceNm).
				Str("departure", departure.Callsign).
				Msg("conflict detected — issuing go-around")

			ac.GoAroundWarned = true
			// Re-enqueue as inbound after go-around. State.Remove + GetOrCreate
			// returns a fresh AircraftState with zero-valued fields, so we must
			// re-set GoAroundWarned on the new object — otherwise the next
			// monitor tick re-fires (root cause of the 2026-05-26 6×-storm).
			s.Remove(ac.Callsign)
			fresh := s.GetOrCreate(ac.Callsign)
			fresh.Airframe = ac.Airframe
			fresh.GoAroundWarned = true
			s.EnqueueLanding(fresh)
			c.recordGoAround(ac.Callsign)

			response := c.composer.GoAroundConflict(
				ac.Callsign,
				s.ActiveRunway,
				departure.Callsign,
			)
			c.transmitTo(ctx, ac.Callsign, response)
		}
	}

	// ── Departure release check ───────────────────────────────────────────────
	// If a departure is held short and all inbounds have cleared the hold-short
	// radius, proactively clear the first departure for takeoff. Silently
	// skip when inside the departure-spacing window — next tick will retry.
	if s.DepartureQueueLen() > 0 && s.TimeSinceLastDeparture() >= DepartureSpacingSec {
		inboundsNear := s.InboundsWithinNm(HoldShortRadiusNm)
		if len(inboundsNear) == 0 {
			next := s.NextReadyDeparture()
			if next != nil && c.positionCheck && !c.isPilotAtHoldShort(next.Callsign, s.ActiveRunway) {
				// Skip: position-check gate says queue head isn't at hold-short.
				next = nil
			}
			if next != nil && !next.AutoReleaseAt.IsZero() && time.Now().Before(next.AutoReleaseAt) {
				// Inside the LUAW gap — scheduleAutoRelease owns this release.
				next = nil
			}
			if next != nil && len(c.departureLineAhead(next.Callsign, s)) > 0 {
				next = nil // traffic still on the runway or ahead in line
			}
			if next != nil && !next.TakeoffCleared && next.HoldingShort {
				// Mark cleared before transmitting to prevent double-issue
				next.TakeoffCleared = true
				cleared := s.ClearForTakeoff(next.Callsign)
				if cleared != nil {
					trafficOnFinal := s.LandingQueueLen()
					response := c.withWake(next.Callsign, c.composer.ClearedForTakeoff(
						next.Callsign,
						s.ActiveRunway,
						s.WindFromMag,
						s.WindKts,
						trafficOnFinal,
						len(s.ActiveDepartures()),
					))
					log.Info().
						Str("callsign", next.Callsign).
						Str("runway", s.ActiveRunway).
						Msg("proactive departure clearance — inbound traffic clear")
					c.transmitTo(ctx, next.Callsign, response)
				}
			}
		}
	}

	// ── Proactive Tacview calls (proactive.go, off by default) ──────────────────
	if c.unknownTrafficCalls {
		c.checkUnknownTraffic(ctx)
	}
	if c.runwayVacateChase {
		c.checkRunwayVacate(ctx)
	}
	if c.departureCalls {
		c.checkDepartures(ctx)
	}
	if c.trafficAlerts {
		c.checkTrafficAlerts(ctx)
	}
}

// transmit sends a text response through the registered TTS→SRS callback.
func (c *ATCController) transmit(ctx context.Context, text string) {
	if c.transmitFn != nil {
		c.transmitFn(ctx, text)
	} else {
		log.Info().
			Str("airfield", c.airfieldState.Airfield.ICAO).
			Str("tx", text).
			Msg("ATC transmit (no TTS wired)")
	}
}

// weatherLoop periodically fetches weather from DCS-gRPC.
func (c *ATCController) weatherLoop(ctx context.Context) {
	ticker := time.NewTicker(120 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.refreshWeather(ctx)
		}
	}
}

// refreshWeather updates weather from DCS-gRPC.
// NOTE: DCS-gRPC weather API varies by version — using default values until
// the correct API endpoint is confirmed for your DCS-gRPC version.
func (c *ATCController) refreshWeather(ctx context.Context) {
	// Default to calm/standard conditions until gRPC weather is wired
	// Active runway will be set by wind once gRPC weather API is confirmed
	// Weather comes from ATIS — no update needed here
}

// pruneLoop periodically removes stale aircraft from state.
func (c *ATCController) pruneLoop(ctx context.Context) {
	ticker := time.NewTicker(c.stalePruneInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.airfieldState.PruneStale(c.staleThreshold)
		}
	}
}

// ── Intent Parser ─────────────────────────────────────────────────────────────

// towerKeywordAliases returns common Whisper misrecognitions for a tower callsign.
func towerKeywordAliases(callsign string) []string {
	aliases := map[string][]string{
		"al minhad tower": {"almanad", "al-minhad", "minhad", "minot", "minhot", "el minhad", "el minha", "elmina", "elm and", "helm a", "el mina", "alma nad", "al minad", "helmet", "helmet on", "helmont", "el menad", "elman", "elma", "el menon", "elmenon", "el menod", "elmena", "almena", "almanar", "almanan", "almanon", "al manan", "manan", "manar", "manon"},
		"al dhafra tower": {"dhafra", "al dhafra", "alfra", "al-dhafra", "ldaf", "ldafa", "ldot", "ldar", "ldar for", "eldar", "eldar for", "el dhafra", "delta for", "delta offer", "delta tower", "al dafra", "dafra", "altitude", "altitude offer", "al dafna", "dafna"},
		"al ain tower":    {"al ain", "alain", "al-ain", "aline", "alan", "el ain"},
	}
	lower := strings.ToLower(callsign)
	if a, ok := aliases[lower]; ok {
		return a
	}
	// Generic: return all words longer than 3 chars
	var out []string
	for _, p := range strings.Fields(lower) {
		if len(p) > 3 && p != "tower" && p != "traffic" {
			out = append(out, p)
		}
	}
	return out
}

// extractFuelState parses a fuel state from text e.g. "state 5.6" → 5.6
func extractFuelState(lower string) float64 {
	idx := strings.Index(lower, "state")
	if idx < 0 {
		return 0
	}
	after := strings.TrimSpace(lower[idx+5:])
	var val float64
	if n, _ := fmt.Sscanf(after, "%f", &val); n == 1 && val > 0 && val < 30 {
		return val
	}
	return 0
}

// isModexReadback returns true for short transmissions that are just a callsign
// acknowledgment — e.g. "032", "Raider 032", "Venom 201". No response needed.
func isModexReadback(lower string) bool {
	// Strip common callsign prefixes
	for _, prefix := range []string{"raider", "reader", "radar", "rater", "venom", "vino", "viper", "wiper", "hyper", "knight", "hitman", "devil"} {
		lower = strings.TrimSpace(strings.TrimPrefix(lower, prefix))
	}
	// What remains should be 2-3 digits only
	lower = strings.TrimSpace(lower)
	if len(lower) < 2 || len(lower) > 4 {
		return false
	}
	for _, c := range lower {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// ParseIntent converts a raw STT transcript into an ATCRequest.
// Returns nil if the transmission is not addressed to this tower.
func ParseIntent(text string, towerCallsign string) *ATCRequest {
	text = shipDigitRe.ReplaceAllString(NameCommand(text), "$1, $2-ship")
	lower := strings.ToLower(text)

	// Extract keywords from callsign for fuzzy matching.
	// "Al Minhad Tower" → check for "minhad" or "al minhad"
	// Whisper often mishears airfield names so we match on the most distinctive word.
	parts := strings.Fields(strings.ToLower(towerCallsign))
	// Use the longest part as the primary keyword (skips "al", "tower" etc)
	primaryKey := parts[0]
	for _, p := range parts {
		if len(p) > len(primaryKey) && p != "tower" && p != "traffic" {
			primaryKey = p
		}
	}
	// Also build common Whisper misrecognitions
	aliases := towerKeywordAliases(towerCallsign)
	
	aliases = append(aliases, extraFieldAliases(towerCallsign)...)

	isCTAF := false
	isDirect := false
	for _, kw := range append([]string{primaryKey}, aliases...) {
		if strings.Contains(lower, kw+" traffic") || strings.Contains(lower, kw+"traffic") {
			isCTAF = true
		}
		// Accept "[field] tower" OR "[field] traffic" as direct address — pilots use both
		if strings.Contains(lower, kw+" tower") || strings.Contains(lower, kw+"tower") ||
			strings.Contains(lower, kw+" traffic") || strings.Contains(lower, kw+"traffic") ||
			strings.Contains(lower, strings.ToLower(towerCallsign)) {
			isDirect = true
		}
	}

	// Also accept bare "tower" or "traffic" address without field name
	if !isDirect && !isCTAF {
		if strings.HasPrefix(lower, "tower,") || strings.HasPrefix(lower, "tower ") ||
			strings.HasPrefix(lower, "traffic,") || strings.HasPrefix(lower, "traffic ") ||
			callsignThenTowerRe.MatchString(lower) ||
			addressedByFieldName(lower, primaryKey, aliases) ||
			addressedByLooseName(lower, towerCallsign) {
			isDirect = true
		}
	}

	if !isDirect && !isCTAF {
		return nil
	}
	cs := extractCallsign(text, towerCallsign)
	if flightSizeLeadRe.MatchString(cs) {
		// The flight size is not a callsign: "Senaki Tower, flight of two
		// F-16s inbound" (Day 2026-10-27 21:02) was answered "flight of two
		// F-16s flight, Senaki Tower". No callsign = say again with one.
		cs = strings.TrimSpace(squadronCallsignRe.FindString(text))
	}
	req := &ATCRequest{
		Raw:      text,
		Callsign: JoinModexDigits(cs),
		Airframe: extractAirframe(lower),
	}
	// "request for taxi" / "requesting for takeoff" — the extra "for" broke
	// every "request X" trigger below (live miss, Senaki 2026-09).
	lower = strings.NewReplacer("requesting for ", "requesting ", "request for ", "request ").Replace(lower)
	// "flight of two, Raider 301, 302" (flight.go): read and taken out, so
	// "two" is not a distance and the wingmen's numbers trigger nothing.
	req.FlightSize, req.Wingmen, lower = parseFlight(lower, req.Callsign)
	req.Option = parseOption(lower)
	// "departing runway 25, will report airborne" promises the call; it is not it.
	var promised bool
	lower, promised = stripAirbornePromise(lower)
	switch {
	case promised && !containsAny(lower, "airborne", "request", "ready", "holding", "hold short", "line up", "lining up", "mayday", "emergency", "abort", "say again"):
		req.Type = RequestReadback
	case containsAny(lower, "mayday", "pan pan", "pan-pan", "emergency") || isIFE(lower):
		// Checked first: a mayday nearly always carries a position ("10 miles
		// south", "turning base", "just airborne"), and any later case would
		// otherwise answer it as a routine pattern call.
		req.Type = RequestEmergency
	case containsAny(lower, "soul on board", "souls on board", "soul onboard", "souls onboard",
		"souls aboard", "persons on board", "people on board"):
		req.Type = RequestSoulsFuel
	case containsAny(lower, "hung ordnance", "hung ordinance", "hung store", "hung bomb", "hung weapon", "hung munition", "hung missile"):
		// Ahead of the position cases for the same reason as emergency.
		// "ordinance" is how Whisper usually spells it.
		req.Type = RequestHungOrdnance
	case isSquawkRequest(lower):
		req.Type = RequestSquawk
	case containsWord(lower, "say again", "say your last", "repeat your last", "say last", "repeat last") &&
		!containsWord(lower, "i say again"):
		// "I say again" is the pilot repeating their own call, not asking for ours.
		req.Type = RequestSayAgain
	case containsAny(lower, "wind check", "winds check", "say wind", "request wind", "say altimeter", "altimeter check", "request altimeter"):
		req.Type = RequestWindCheck
	case containsAny(lower, "clear traffic", "clear of traffic", "airborne", "departing", "wheels up", "wheels-up"):
		// Departure release — pilot is clear of the pattern (works on tower or CTAF).
		// "Senaki Tower, Raiders 306, wheels up" was asked to say again on DCS3 2026-10-20.
		req.Type = RequestClearTraffic
	case containsWord(lower, "rolling", "on the roll"):
		// CTAF self-announced takeoff roll: "Senaki traffic, Raider 302, rolling
		// runway 09". Whole-word so "patrolling" doesn't match.
		req.Type = RequestRolling
	case !containsAny(lower, "initial", "inbound", "final", "overhead", "straight", "rtb", "return") &&
		(containsWord(lower, "seven dme", "7 dme", "seven miles", "7 miles", "five miles", "5 miles") ||
			containsAny(lower, "cleared airspace", "dme", "d.m.e", "d m e")):
		// Post-departure distance check-in. Whisper often transcribes "7 DME"
		// as "seven mile DME" — catch any DME mention so it doesn't fall
		// through to RequestDistanceInitial. Whole-word, and never on a call
		// with arrival words: as substrings "15 miles inbound" / "17 miles"
		// matched "5 miles" / "7 miles" and handed arrivals to Command.
		req.Type = RequestDistanceCheck
	case !containsAny(lower, "initial", "inbound", "final", "overhead", "straight", "rtb", "return") &&
		(containsWord(lower, "handoff", "hand off", "handover", "hand over") ||
			containsAny(lower, "frequency change", "freq change", "request switch", "request frequency")):
		// A departure asking for the handoff before 7 DME (Day 2026-10-19
		// 18:32 "Tower, Raider 033, handoff." got "you were broken"): the same
		// answer as the 7 DME call - over to Command.
		req.Type = RequestDistanceCheck
	case containsDistanceMiles(lower) && containsAny(lower, "initial", "mile", "inbound") &&
		!containsWord(lower, "final"):
		// "10 mile final" is a landing call, not an inbound report — it falls
		// through to RequestLandingClear. The IMC and hung-ordnance replies
		// ask for exactly that call.
		// 3 mile initial = overhead break entry; others = inbound position report
		dist := extractDistanceMilesInt(lower)
		req.DistanceNm = dist
		if dist <= 3 {
			req.Type = RequestOverhead
		} else {
			req.Type = RequestDistanceInitial
		}
	case containsAny(lower, "overhead", "over the field", "initial overhead"):
		req.Type = RequestOverhead
	case containsAny(lower, "downwind"):
		req.Type = RequestDownwind
	case containsWord(lower, "base") && !containsWord(lower, "to base", "home base", "rtb"):
		// Whole-word, and not "returning to base" / "home base" — those are
		// inbound calls, handled by the bare-inbound case below.
		req.Type = RequestBase
	case containsAny(lower, "traffic in sight") ||
		(containsWord(lower, "visual", "tally") && !containsWord(lower, "visual approach", "request visual")):
		// "request visual (approach)" is an approach request, not traffic in sight.
		req.Type = RequestTrafficInSight
	case containsAny(lower, "negative contact", "no contact", "no joy"):
		req.Type = RequestNegativeContact
	case containsAny(lower,
		// Standard
		"runway vacated", "vacated", "clear of runway", "off the runway",
		// Clear runway variants
		"clear runway", "cleared runway", "clearing runway", "runway clear",
		"runway cleared", "cleared the runway", "clear of", "clear active",
		"clear the active", "cleared the active", "clearing the active",
		"cleared active", "clearing active", "runway is clear", "runway is vacated",
		// Clear traffic variants (post-departure)
		"clear traffic", "cleared traffic", "clearing traffic", "clear of traffic",
		"cleared of traffic", "clear the pattern", "clear pattern",
		// Off runway variants
		"off runway", "off the active", "exiting runway", "exited runway",
		"runway exit", "leaving runway", "left the runway",
		// Phonetic mishears
		"clear active runway", "clear of active"):
		req.Type = RequestRunwayVacated
	case containsAny(lower, "wheels down", "touchdown", "touch down", "touched down", "landed",
		"on deck", "on the deck", "on the ground", "down and safe", "safe on deck", "wheels on the ground") &&
		!containsAny(lower, "final", "base", "downwind", "initial", "mile", "dme", "overhead", "break", "request", "approach", "straight in"):
		// Operator 2026-10-16: "'Tower, Raider 303, wheels down' - this means he
		// landed but not clear the runway yet". Not with approach words: "3 mile
		// final, wheels down" is still the landing call, gear volunteered.
		req.Type = RequestTouchdown
	case containsAny(lower, "straight in", "straight-in", "instrument approach", "rnav", "visual approach") ||
		containsWord(lower, "ils", "i l s", "request visual"):
		// "ils" whole-word only — as a substring it hit "details" / "fails".
		req.Type = RequestStraightIn
	case containsAny(lower, "break", "initial"):
		// Only classify as break if not part of "radio check" etc.
		// "initial" alone is the overhead-break entry call — same intent.
		if !containsAny(lower, "radio", "check") {
			req.Type = RequestBreak
		}
	case (containsAny(lower, "inbound", "intent to land", "intend to land", "intending to land", "intention to land", "intentions to land") ||
		containsWord(lower, "rtb", "returning to base", "return to base")) &&
		!containsAny(lower, "initial", "mile"):
		// "...inbound" / "returning to base" alone — treat as distance initial
		// at unknown distance. "Raider 312 is 020 for 38, intent to land" went
		// unanswered twice at Senaki (Day 2026-10-16 19:32).
		req.Type = RequestDistanceInitial
	case containsAny(lower, "holding short", "hold short", "short of runway", "at the hold", "holding point", "holding position") ||
		containsWord(lower, "holding") && !containsAny(lower, "angels", "altitude", "feet", "pattern", "mile", "fuel", "state", "stack", "orbit",
			"taxi", "parking", "ramp", "start", "spot"):
		// "holding" without "short" (Day 2026-10-19 18:28 "Tower, Raider 033,
		// holding at nine." got "unable to copy") - on a tower frequency a
		// held jet is at the hold short. Not "holding angels 5" / "holding
		// over the field, 5 miles": those are airborne.
		req.Type = RequestHoldingShort
	case containsAny(lower, "request takeoff", "request departure", "ready for departure", "ready for takeoff",
		"requesting takeoff", "requesting departure",
		"line up", "lining up", "lineup"):
		req.Type = RequestTakeoffClear
	case containsAny(lower, "request startup", "ready for startup", "ready to start", "request start",
		"requesting startup", "requesting start",
		// "ready to start" matched but "ready for start" did not, while the
		// takeoff case above takes "ready for departure"/"ready for takeoff".
		// Pilots carry the "ready for" form across all three phases.
		"ready for start", "engine start", "start engines"):
		req.Type = RequestStartup
	case containsAny(lower, "pushing command", "pushing to command",
		"switching command", "switching to command", "switching over to command", "switching over",
		"push command",
		// "channel four" / button 4 is the Command preset on all three towers
		// (pkg/airfield/{omdm,omam,omal}.go HandoffPreset). Pilots routinely
		// shorten the §9 handoff response to "pushing button 4" / "pushing 4".
		"pushing button", "pushing channel", "pushing 4", "pushing four"):
		// Pilot is announcing a freq change to Command — courtesy ack, no
		// need to re-issue freq/preset (handoff was already given at 7 DME).
		req.Type = RequestPushingCommand
	case containsAny(lower, "request taxi", "request ground", "taxi to", "ready to taxi",
		"requests taxi", "requested taxi", "requesting taxi", "requesting ground",
		"request clearance", "requesting clearance", "requests clearance", "requested clearance",
		"clearance to the active", "clearance to active", "clearance to taxi", "clearance for taxi",
		// Live misses from Foothold Akrotiri (.222:6046), 2026-09-15: Venom
		// flight said "ready for taxi" and "request tower taxi", both fell
		// through to RequestUnknown, and the flight got silence on a correctly
		// addressed call. "tower taxi" is Whisper folding the prompt's own
		// callsign into "request taxi" -- the prompt feeds it both.
		"ready for taxi", "ready taxi", "taxi for departure", "tower taxi",
		// Senaki 2026-10-14: "Tower, Venom 201, request permission to the
		// active" got "say again" — a taxi request with no "taxi" in it.
		"permission to the active", "permission to active", "permission to taxi"):
		req.Type = RequestTaxiClear
	case containsAny(lower, "on final", "final", "request landing", "cleared to land", "full stop",
		// Senaki 2026-11-15: "Raider 312, request to land" (x2) and "wishes
		// to land" all got "say again" -- only "request landing" matched.
		"request to land", "requests to land", "requesting to land", "request land",
		"wish to land", "wishes to land", "wishing to land") ||
		req.Option != composer.OptionNone:
		// A bare "request touch and go" / "low approach" / "the option" is a
		// landing request; landingClearance picks the wording from req.Option.
		req.Type = RequestLandingClear
	case containsAny(lower, "going around", "go around", "missed approach"):
		req.Type = RequestGoAround
	case containsAny(lower, "radar check", "radar contact", "request radar", "radar service"):
		req.Type = RequestRadarCheck
	case containsAny(lower, "request altitude", "altitude check", "altitude request", "what altitude", "assigned altitude"):
		req.Type = RequestAltitude


	case activeRunwayRe.MatchString(lower):
		// The wind check reply names the runway in use. Late in the switch, so
		// a call that also carries a request still gets the request handled.
		req.Type = RequestWindCheck
	case containsAny(lower, "radio check", "radio ops check", "comm check", "comms check", "com check", "comcheck", "comp check", "how copy",
		"checking in", "check in", "green jet", "engines running", "engines online"):
		// A bare "checking in" is a first call with no request yet — answer it
		// like a radio check ("loud and clear, go ahead") rather than "say
		// again". Late in the switch, so a check-in carrying a position or
		// request still gets that handling. Live miss, Akrotiri 2026-09-13.
		// "Green jet" after startup is the same first call (Day 2026-10-19
		// 19:18 "Senaki traffic, Raider 302, green jet." got "say again").
		req.Type = RequestRadioCheck
	case containsAny(lower, "wilco", "roger", "copy", "affirm", "negative",
		"taxiing", "taxying"):
		// "taxiing runway X" is a status call after a taxi clearance — treat
		// as a readback so the controller doesn't re-prompt or fall through
		// to "unable to copy".
		req.Type = RequestReadback
	case isModexReadback(lower):
		// Short numeric-only transmission e.g. "032" or "Raider 032" — pilot acknowledging
		req.Type = RequestReadback
	default:
		req.Type = RequestUnknown
	}
	return req
}

// normalizeCallsign fixes known Whisper mishearings of squadron callsigns.
func normalizeCallsign(text string) string {
	replacements := [][]string{
		// Raider mishears
		{"reader", "Raider"},
		{"raider", "Raider"},
		{"radar", "Raider"},
		{"header", "Raider"},
		{"rater", "Raider"},
		{"raiders", "Raider"},
		// Whisper sometimes hears "zero" (in spoken modex "0 3 2") as "zoo"
		// — repair so callsign extractor sees a digit and Tacview lookup hits.
		{" zoo ", " zero "},
		// Venom mishears
		{"venom", "Venom"},
		{"vino", "Venom"},
		{"venue", "Venom"},
		{"demon", "Venom"},
		// Viper mishears (F-16 generic flight callsign)
		{"viper", "Viper"},
		{"wiper", "Viper"},
		{"hyper", "Viper"},
		{"vipers", "Viper"},
	}
	lower := strings.ToLower(text)
	for _, pair := range replacements {
		if strings.Contains(lower, pair[0]) {
			idx := strings.Index(lower, pair[0])
			text = text[:idx] + pair[1] + text[idx+len(pair[0]):]
			lower = strings.ToLower(text)
		}
	}
	// "Veta 201" (Senaki 2026-10-15 18:34) was Venom 201's taxi call and the
	// phantom headed the departure queue. Only before a number, so no real
	// word that merely contains "veta" is touched. Backstop to the radio-based
	// merge in reconcileOrigin.
	text = vetaRe.ReplaceAllString(text, "Venom$1")
	// "Tower, Raider zero three three, green check, ready to taxi" (Kutaisi
	// 2026-12-17 23:32) went unanswered as a call with no callsign: Whisper
	// wrote the modex in words. Only after a squadron word, three digits.
	text = spokenModexRe.ReplaceAllStringFunc(text, func(m string) string {
		f := strings.Fields(strings.ReplaceAll(m, "-", " "))
		out := ""
		for _, w := range f[1:] {
			out += spokenDigit[strings.ToLower(w)]
		}
		return f[0] + " " + out
	})
	return text
}

var spokenDigit = map[string]string{"zero": "0", "one": "1", "two": "2", "three": "3", "four": "4", "five": "5",
	"six": "6", "seven": "7", "eight": "8", "nine": "9", "niner": "9"}

var spokenModexRe = regexp.MustCompile(`(?i)\b(?:Raider|Venom|Viper)(?:[\s-]+(?:zero|one|two|three|four|five|six|seven|eight|niner|nine)\b){3}`)

var vetaRe = regexp.MustCompile(`(?i)\bvett?a\b([\s-]*\d)`)

// JoinModexDigits folds a modex Whisper wrote digit by digit back into one
// number: "Venom 2-0-3" and "Venom 2 0 3" become "Venom 203", so one jet is
// not tracked twice (Senaki 2026-10-15 19:43 answered and tracked "Venom
// 2-0-3"). Only for three digits or more: "Viper 1-1" stays a flight-member
// callsign rather than becoming "Viper 11". Lookups against Tacview already
// ignore dashes and spaces (compactCallsign).
func JoinModexDigits(cs string) string {
	f := strings.Fields(strings.ReplaceAll(cs, "-", " "))
	i := 0
	for i < len(f) && !isDigits(f[i]) {
		i++
	}
	j := i
	for j < len(f) && isDigits(f[j]) {
		j++
	}
	if j-i < 2 || j < len(f) {
		return cs
	}
	joined := strings.Join(f[i:j], "")
	if len(joined) < 3 {
		return cs
	}
	return strings.Join(append(f[:i:i], joined), " ")
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func extractCallsign(text, towerCallsign string) string {
	text = normalizeCallsign(text)
	text = stripLeadingFiller(text)
	lower := strings.ToLower(text)
	towerLower := strings.ToLower(towerCallsign)
	idx := strings.Index(lower, towerLower)
	if idx < 0 && strings.HasPrefix(towerLower, "al ") {
		// Pilots routinely drop the "Al " prefix ("Minhad Tower" / "Dhafra Tower").
		// Retry with the short form before falling through to the comma-only path.
		short := towerCallsign[3:]
		if i := strings.Index(lower, strings.ToLower(short)); i >= 0 {
			idx = i
			towerCallsign = short
			towerLower = strings.ToLower(short)
		}
	}
	if idx < 0 {
		// Tower name not found — bare "traffic/tower, [callsign], ..." format
		// Extract second comma-delimited segment as callsign
		parts := strings.Split(text, ",")
		if len(parts) >= 2 {
			cs := strings.TrimSpace(parts[1])
			if cs != "" && !strings.Contains(strings.ToLower(cs), "traffic") && !strings.Contains(strings.ToLower(cs), "tower") {
				// Only if it still looks like a callsign. "Senaki traffic Raider
				// 302, clear active 09" (no comma after "traffic", DCS3
				// 2026-10-15 16:03:14) made the second segment "clear active 09",
				// which trimmed to nothing and went out as ", Senaki Tower, ...".
				if t := trimTrailingTriggers(cs); hasModex(t) {
					return t
				}
			}
		}
		// Comma-less last resort: scan for a known squadron word + modex.
		if m := squadronCallsignRe.FindString(text); m != "" {
			return strings.TrimSpace(m)
		}
		return ""
	}
	before := strings.TrimRight(strings.TrimSpace(text[:idx]), ", ")
	if before != "" {
		parts := strings.Split(before, ",")
		if cs := strings.TrimSpace(parts[len(parts)-1]); cs != "" {
			return trimTrailingTriggers(cs)
		}
	}
	after := strings.TrimLeft(strings.TrimSpace(text[idx+len(towerCallsign):]), ", ")
	parts := strings.Split(after, ",")
	if len(parts) > 0 {
		return trimTrailingTriggers(strings.TrimSpace(parts[0]))
	}
	return ""
}

// hasModex reports whether cs holds a word followed by a number, the shape of
// every squadron callsign ("Raider 302", "Venom 2-0-3").
func hasModex(cs string) bool {
	return modexShapeRe.MatchString(cs)
}

var modexShapeRe = regexp.MustCompile(`(?i)[a-z]{3,}[\s-]*\d`)

// trimTrailingTriggers strips known intent-trigger phrases from the tail of
// what extractCallsign returned. Pilots routinely run callsign + request
// together with no comma ("Raider 032 radar check") and Whisper sometimes
// drops the comma even when said. Without this, the callsign field carries
// the request along with it ("Raider 032 radar check.") and Tacview lookups
// miss the actual modex-keyed contact ("Raider 032").
func trimTrailingTriggers(cs string) string {
	triggers := []string{
		// radio / radar / comm checks (incl. common Whisper mishears)
		"radar check", "raider check", "radio check",
		"comm check", "comms check", "comp check", "com check", "comcheck",
		// requests
		"request taxi", "request ground", "request takeoff", "request departure",
		"request landing", "request startup", "request start",
		// requesting X variants (Whisper often hears the -ing form)
		"requesting taxi", "requesting ground", "requesting takeoff", "requesting departure",
		"requesting startup", "requesting start", "requesting clearance",
		"requesting overhead", "requesting straight", "requesting",
		// line up variants — also fired by pilots reporting they've entered the runway
		"line up", "lining up",
		// pattern / state calls
		"holding short", "hold short", "ready for", "ready to",
		"airborne", "departing", "inbound", "rolling", "on the roll", "request for",
		"say again", "wind check", "say altimeter", "low approach", "the option",
		"hung ordnance", "hung ordinance", "hung store",
		"on final", " final", "turning final", "short final", "on short",
		"straight in", "straight-in", "full stop", "touch and go",
		"3 mile", "three mile", "3-mile", "three-mile",
		"downwind", "turning downwind",
		"base", "turning base",
		"overhead", "initial",
		"clear active", "cleared active", "clear the active", "clear of runway", "clear of", "is clear", "runway vacated",
		"going around", "go around", "missed approach",
		"declaring", "in-flight", "in flight",
		// distance / handoff
		"pushing command", "switching command", "switching over to command", "switching over", "push command",
		"pushing button", "pushing channel", "pushing 4", "pushing four",
		"taxiing", "taxying",
		"7 dme", "seven dme", "cleared airspace",
		// Whisper often inserts "mile" between the number and "dme"
		"7 mile", "seven mile", "mile dme", "miles dme", "dme",
		// emergencies
		"mayday", "pan pan", "emergency", "declare",
		// squawk questions: "Senaki Tower, what squawk do you want me to get?"
		"what squawk", "what's my squawk", "what is my squawk", "which squawk", "confirm squawk",
		"request squawk", "requests squawk", "requesting squawk", "say squawk", "say my squawk",
	}
	lower := strings.ToLower(cs)
	cut := len(cs)
	for _, t := range triggers {
		if i := strings.Index(lower, t); i >= 0 && i < cut {
			cut = i
		}
	}
	cs = stripTrailingConnectors(strings.TrimSpace(strings.Trim(cs[:cut], ", .")))
	// A callsign ends at its number. Whatever words follow it are the request
	// in a phrasing the list above doesn't know — "Venom 203 requests taxi to
	// the active", "Venom 201 reporting 9 miles" (Senaki, 2026-10-14). Those
	// became the callsign, put a phantom aircraft at the head of the departure
	// queue that blocked the real one's auto-release, and inflated the
	// landing sequence. Cut after the number whenever a word follows it.
	if m := callsignHeadRe.FindStringSubmatch(cs); m != nil {
		cs = m[1]
	}
	return cs
}

// callsignHeadRe matches "<word> [<word>] <number>" followed by more words,
// capturing the callsign part. The number may be spoken in groups ("3-0-2",
// "2 1").
var callsignHeadRe = regexp.MustCompile(`^([A-Za-z][A-Za-z'-]*(?:\s+[A-Za-z][A-Za-z'-]*)?[\s-]*\d(?:[\s-]?\d){0,3})\s+[A-Za-z]`)

// stripLeadingFiller drops common preamble phrases that pilots prepend before
// their callsign ("this is Viper 27..."). Run before extractCallsign's tower
// lookup so the trailing extracted callsign isn't polluted with filler.
func stripLeadingFiller(text string) string {
	prefixes := []string{
		"this is ", "i am ", "i'm ", "we are ", "we're ",
	}
	for _, p := range prefixes {
		lower := strings.ToLower(text)
		for {
			idx := strings.Index(lower, p)
			if idx < 0 {
				break
			}
			text = text[:idx] + text[idx+len(p):]
			lower = strings.ToLower(text)
		}
	}
	return text
}

// stripTrailingConnectors removes linking verbs and articles left on the tail
// after trimTrailingTriggers cuts at an intent word — pilots say "Venom 200 is
// airborne" so "airborne" gets cut but "is" trails. Apply iteratively to chew
// through "Venom 200 is now" → "Venom 200".
func stripTrailingConnectors(cs string) string {
	connectors := []string{"is", "was", "are", "were", "now", "currently", "the", "a", "an"}
	for {
		trimmed := strings.TrimRight(cs, " ,.\t")
		lowerTrim := strings.ToLower(trimmed)
		matched := false
		for _, c := range connectors {
			if strings.HasSuffix(lowerTrim, " "+c) {
				trimmed = trimmed[:len(trimmed)-len(c)-1]
				matched = true
				break
			}
		}
		cs = strings.TrimRight(trimmed, " ,.\t")
		if !matched {
			return cs
		}
	}
}

func extractAirframe(lower string) string {
	for key, name := range map[string]string{
		"hornet": "Hornet", "f-18": "Hornet", "f/a-18": "Hornet", "fa-18": "Hornet", "fa 18": "Hornet",
		"viper": "Viper", "f-16": "Viper",
		"warthog": "Warthog", "hog": "Warthog", "a-10": "Warthog",
	} {
		if strings.Contains(lower, key) {
			return name
		}
	}
	return ""
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// nonWordRe splits a lowercased transcript into words for containsWord.
var nonWordRe = regexp.MustCompile(`[^a-z0-9]+`)

// containsWord is containsAny with whole-word matching, for short triggers
// that otherwise hit inside other words ("base" in "database", "ils" in
// "details", "rolling" in "patrolling"). Punctuation and whitespace runs
// collapse to one space, so multi-word phrases match across "turning, base".
// s must already be lowercase.
func containsWord(s string, words ...string) bool {
	padded := " " + nonWordRe.ReplaceAllString(s, " ") + " "
	for _, w := range words {
		if strings.Contains(padded, " "+w+" ") {
			return true
		}
	}
	return false
}

// ── Distance extraction helpers ──────────────────────────────────────────────────

// numberWords maps spoken numbers to integers for distance extraction.
var numberWords = map[string]int{
	"one": 1, "two": 2, "three": 3, "four": 4, "five": 5,
	"six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"fifteen": 15, "twenty": 20, "thirty": 30, "forty": 40, "fifty": 50,
}

// distanceMilesRe matches "3 mile", "12 miles", "8 nm", "30 nautical" etc.
// The digit must immediately precede a miles/nm token so unrelated numbers
// (altitudes, channels, callsign suffixes) don't trigger a false positive.
// The hyphen: Whisper writes "10-mile initial" (DCS3 2026-10-15 16:17:15),
// which missed this and fell to the break case ("break acknowledged").
var distanceMilesRe = regexp.MustCompile(`\b(\d{1,3})\s*-?\s*(?:miles?|nm|nautical)\b`)

// containsDistanceMiles returns true if the text contains a numeric or word distance.
func containsDistanceMiles(lower string) bool {
	if distanceMilesRe.MatchString(lower) {
		return true
	}
	for word := range numberWords {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

// extractDistanceMilesInt is an alias for extractDistanceMiles for clarity.
func extractDistanceMilesInt(text string) int {
	return extractDistanceMiles(text)
}

// extractDistanceMiles pulls a nautical mile distance from a transmission.
// Returns 0 if none found.
func extractDistanceMiles(text string) int {
	lower := strings.ToLower(text)
	if m := distanceMilesRe.FindStringSubmatch(lower); m != nil {
		val := 0
		fmt.Sscanf(m[1], "%d", &val)
		return val
	}
	for word, val := range numberWords {
		if strings.Contains(lower, word) {
			return val
		}
	}
	return 0
}

// ── Coordinate helpers ────────────────────────────────────────────────────────

const (
	pgOriginLat  = 25.8674
	pgOriginLon  = 56.0941
	metersPerDeg = 111320.0
)

func latToX(lat float64) float64 {
	return (lat - pgOriginLat) * metersPerDeg
}

func lonToZ(lon float64) float64 {
	return (lon - pgOriginLon) * metersPerDeg * math.Cos(pgOriginLat*math.Pi/180)
}

func (c *ATCController) String() string {
	return fmt.Sprintf("ATCController[%s]", c.airfieldState.Airfield.ICAO)
}

// UpdateWeatherFromLua updates airfield weather from the ATCWeather.lua UDP export.
// windFromTrue is degrees true; MagVar is applied internally.
// windKts is in knots. altimeterInHg is in inches of mercury.
// Routes through UpdateWeather so wind-shift / runway-change detection fires
// on mid-mission weather updates too.
func (c *ATCController) UpdateWeatherFromLua(windFromTrue, windKts, altimeterInHg float64) {
	c.UpdateWeather(windFromTrue, windKts, altimeterInHg, 10.0)
}

// SortedInboundsByDistance returns callsigns of current inbounds sorted by
// distance to the field — closest first. Uses Tacview data when available,
// falls back to arrival queue order.
func (c *ATCController) SortedInboundsByDistance() []string {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()

	type distEntry struct {
		callsign string
		dist     float64
	}
	var entries []distEntry
	for cs, contact := range c.allPositions {
		if time.Since(contact.UpdatedAt) > 30*time.Second {
			continue
		}
		// Only include aircraft that are inbound (descending toward field)
		phase := contact.DetectedPhase
		if phase == "inbound" || phase == "pattern" {
			dist := haversineNm(orb.Point{contact.Lon, contact.Lat}, c.airfieldState.Airfield.Center)
			entries = append(entries, distEntry{cs, dist})
		}
	}
	// Sort closest first
	for i := 0; i < len(entries)-1; i++ {
		for j := i + 1; j < len(entries); j++ {
			if entries[j].dist < entries[i].dist {
				entries[i], entries[j] = entries[j], entries[i]
			}
		}
	}
	result := make([]string, len(entries))
	for i, e := range entries {
		result[i] = e.callsign
	}
	return result
}

// NearestInboundAhead returns the callsign and distance of the nearest inbound
// aircraft that is closer to the field than the given callsign. Returns "" if none.
func (c *ATCController) NearestInboundAhead(callsign string) (string, float64) {
	sorted := c.SortedInboundsByDistance()
	c.allPositionsMu.RLock()
	myContact := c.lookupContact(callsign)
	c.allPositionsMu.RUnlock()

	if myContact == nil {
		return "", 0
	}
	myDist := haversineNm(orb.Point{myContact.Lon, myContact.Lat}, c.airfieldState.Airfield.Center)

	for _, cs := range sorted {
		if cs == callsign {
			continue
		}
		c.allPositionsMu.RLock()
		contact := c.allPositions[cs]
		c.allPositionsMu.RUnlock()
		if contact == nil {
			continue
		}
		theirDist := haversineNm(orb.Point{contact.Lon, contact.Lat}, c.airfieldState.Airfield.Center)
		if theirDist < myDist {
			return cs, theirDist
		}
	}
	return "", 0
}

// sequencedArrivalResponse builds the inbound/3-mile-initial reply with traffic
// awareness. When seqNum > 1 and Tacview can identify the lead, name them and
// give the in-trail distance. Otherwise fall back to a generic count.
// wheelsDownPhrases are the ways a pilot reports the gear is already out. A
// controller who hears any of these does not issue the wheels-down check.
var wheelsDownPhrases = []string{
	"gear down", "gear's down", "gears down", "wheels down",
	"three down", "three green", "gear check complete", "dirty up", "dirtied up",
}

// oweWheelsCheck reports whether this transmission should carry the military
// wheels-down check, and marks it issued when it should. Military controllers
// owe the check once per approach — day and night — unless the pilot has
// already reported gear down (FAA JO 7110.65 military procedures).
//
// Has a side effect by design: the caller composes exactly one response per
// transmission, so marking here keeps the "once per approach" bookkeeping next
// to the decision instead of duplicating it at every call site.
func (c *ATCController) oweWheelsCheck(ac *state.AircraftState, raw string) bool {
	lower := strings.ToLower(raw)
	for _, p := range wheelsDownPhrases {
		if strings.Contains(lower, p) {
			// Pilot volunteered it — treat the approach as checked so a later
			// call in the same approach doesn't re-issue.
			if ac != nil {
				ac.WheelsChecked = true
			}
			return false
		}
	}
	// No aircraft record (shouldn't happen on a live call) — issue it rather
	// than silently skip a safety callout.
	if ac == nil {
		return true
	}
	if ac.WheelsChecked {
		return false
	}
	ac.WheelsChecked = true
	return true
}

func (c *ATCController) sequencedArrivalResponse(callsign string, s *state.AirfieldState, seqNum int) string {
	// Pattern altitude and direction of traffic are required elements of the
	// arrival call (7110.65 3-10-12). Both come straight off the airfield
	// config; the composer drops whichever the config leaves unset.
	patternAlt := s.Airfield.PatternAltFt
	brk := s.Airfield.BreakDirections[s.ActiveRunway]
	if seqNum <= 1 {
		return c.composer.InboundAck(callsign, s.ActiveRunway, s.WindFromMag, s.WindKts, s.AltimeterInHg, patternAlt, brk, 0)
	}
	leadCS, leadDist := c.NearestInboundAhead(callsign)
	if leadCS != "" {
		return c.composer.SequencedInitialAck(callsign, 0, s.ActiveRunway, patternAlt, brk, s.AltimeterInHg, seqNum, leadCS, int(leadDist+0.5))
	}
	return c.composer.InboundAck(callsign, s.ActiveRunway, s.WindFromMag, s.WindKts, s.AltimeterInHg, patternAlt, brk, seqNum-1)
}

// lookupContact does a case-insensitive lookup against allPositions. Tacview
// stores the raw modex from DCS (e.g. "RAIDER 036" all-caps for player FERGI)
// while ParseIntent / normalizeCallsign produce title-cased queries
// ("Raider 036"). Direct map lookup misses when those don't match. Caller
// must hold allPositionsMu (read-locked is enough).
func (c *ATCController) lookupContact(callsign string) *TacviewContact {
	// A player who took over a slot keeps the previous pilot's name in Tacview (Bacon, Raider 031, in the jet Tacview
	// called "Raider 306 | Turbo", 2026-11-06); DCS says who is really in it (RefreshPlayerAliases).
	if k, ok := c.playerAlias[compactCallsign(callsign)]; ok {
		if ct, ok := c.allPositions[k]; ok {
			return ct
		}
	}
	stale := func(k string) bool {
		w, ok := c.aliasKeys[k]
		return ok && w != compactCallsign(callsign)
	}
	if c, ok := c.allPositions[callsign]; ok && !stale(callsign) {
		return c
	}
	for k, v := range c.allPositions {
		if strings.EqualFold(k, callsign) && !stale(k) {
			return v
		}
	}
	// Tacview keys don't space the number consistently ("Raider033" on
	// Training 1, "Raider 331" on foothold) while callsigns parsed off the
	// radio always come out "Raider 033". Compare with spaces and dashes gone.
	want := compactCallsign(callsign)
	if want == "" {
		return nil
	}
	for k, v := range c.allPositions {
		if compactCallsign(k) == want && !stale(k) {
			return v
		}
	}
	return nil
}

// PlayerFix is a connected player and where DCS says their jet is.
type PlayerFix struct {
	Callsign string // "Raider 031"
	Lat, Lon float64
}

// RefreshPlayerAliases matches each player DCS says is flying to a Tacview jet when Tacview has no jet under their
// name: the pilot name Tacview shows is the one the slot was first flown under, so a pilot who takes over a slot keeps
// the last pilot's name there. Only players with no jet of their own name are matched, to a jet whose name is no
// connected player's, nearest first, within 1 NM.
func (c *ATCController) RefreshPlayerAliases(players []PlayerFix) {
	c.allPositionsMu.Lock()
	defer c.allPositionsMu.Unlock()
	names := map[string]bool{}
	for _, p := range players {
		names[compactCallsign(p.Callsign)] = true
	}
	type cand struct {
		want, key string
		d         float64
	}
	var cands []cand
	for _, p := range players {
		want := compactCallsign(p.Callsign)
		own := false
		for k, ct := range c.allPositions {
			if compactCallsign(k) == want && time.Since(ct.UpdatedAt) < 60*time.Second {
				own = true
				break
			}
		}
		if own {
			continue
		}
		for k, ct := range c.allPositions {
			if !strings.HasPrefix(ct.ObjType, "Air") || strings.Contains(ct.ObjType, "Rotor") || time.Since(ct.UpdatedAt) > 30*time.Second || names[compactCallsign(k)] {
				continue
			}
			if d := haversineNm(orb.Point{p.Lon, p.Lat}, orb.Point{ct.Lon, ct.Lat}); d <= 1.0 {
				cands = append(cands, cand{want, k, d})
			}
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].d < cands[j].d })
	alias, keys := map[string]string{}, map[string]string{}
	for _, cd := range cands {
		if _, ok := alias[cd.want]; ok {
			continue
		}
		if _, ok := keys[cd.key]; ok {
			continue
		}
		alias[cd.want], keys[cd.key] = cd.key, cd.want
	}
	c.playerAlias, c.aliasKeys = alias, keys
}

// PlayerAlias is the Tacview key standing in for this player's jet, for logging; "" when none.
func (c *ATCController) PlayerAlias(callsign string) string {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	return c.playerAlias[compactCallsign(callsign)]
}

// compactCallsign lowercases a callsign and drops spaces and dashes.
func compactCallsign(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(s))
}

// UpdateAnyPosition records position for ANY Tacview aircraft and updates ATC
// state. unitName / objType are the raw ACMI Name= and Type= fields; they are
// what findCarrierContact uses to tell the flat-top from its escorts, since
// the callsign key is often a shared Group= label.
func (c *ATCController) UpdateAnyPosition(callsign, unitName, objType string, lon, lat, altFt, speedKts, headingDeg, vertSpeedFpm float64) {
	c.allPositionsMu.Lock()
	if c.allPositions[callsign] == nil {
		c.allPositions[callsign] = &TacviewContact{Callsign: callsign}
	}
	contact := c.allPositions[callsign]
	if unitName != "" {
		contact.UnitName = unitName
	}
	if objType != "" {
		contact.ObjType = objType
	}
	contact.Lon = lon
	contact.Lat = lat
	contact.AltFt = altFt
	contact.SpeedKts = speedKts
	contact.HeadingDeg = headingDeg
	contact.VertSpeedFpm = vertSpeedFpm
	contact.UpdatedAt = time.Now()
	contact.noteGroundMovement(contact.UpdatedAt)
	c.noteWake(contact)
	c.lastFeedAt = contact.UpdatedAt
	c.allPositionsMu.Unlock()
	// Also update tracked state if this aircraft has checked in
	c.airfieldState.UpdatePosition(callsign, orb.Point{lon, lat}, altFt, speedKts)
}

// SetDCSHeading records DCS's own heading for a contact (see DCSHeadingDeg).
func (c *ATCController) SetDCSHeading(callsign string, deg float64) {
	c.allPositionsMu.Lock()
	if contact := c.allPositions[callsign]; contact != nil {
		contact.DCSHeadingDeg = deg
	}
	c.allPositionsMu.Unlock()
}

// SetWeather injects static weather — used by ATIS-only Training VM mode.
func (c *ATCController) SetWeather(windDir, windKts, ceilFt, altInHg float64) {
	c.airfieldState.UpdateWeather(windDir, windKts, altInHg, ceilFt)
}

// SetFullWeather sets wind, altimeter, ceiling, visibility, and night in one
// shot for the tower / marshal-only paths. SetWeather alone leaves CeilingFt
// at zero because UpdateWeather has no ceiling parameter — that's the bug
// dashboard /status was hitting. Sentinel value -1 means "unset" — for
// ceiling we clamp to a high (clear) number so the flight-mode calc doesn't
// flip to IFR on a negative ceiling.
func (c *ATCController) SetFullWeather(windDir, windKts, ceilFt, visNm, altInHg float64, isNight bool) {
	if ceilFt < 0 {
		ceilFt = 25000
	}
	if windDir < 0 {
		windDir = 0
	}
	c.airfieldState.UpdateFlightConditions(ceilFt, visNm, isNight)
	c.airfieldState.UpdateWeather(windDir, windKts, altInHg, visNm)
}

// SetMissionTime records the current in-sim time (Tacview ReferenceTime + offset).
// Called from the Tacview reader on every #<seconds> tick.
func (c *ATCController) SetMissionTime(t time.Time) {
	c.missionTime.Store(t)
}

// GetMissionTime returns the last reported in-sim time and ok=true. Returns
// ok=false when Tacview hasn't sent a ReferenceTime yet (replay loop start or
// telemetry offline).
func (c *ATCController) GetMissionTime() (time.Time, bool) {
	v := c.missionTime.Load()
	if v == nil {
		return time.Time{}, false
	}
	t, ok := v.(time.Time)
	return t, ok && !t.IsZero()
}

// GetAirfieldStateSnapshot returns a dashboard-friendly state snapshot.
func (c *ATCController) GetAirfieldStateSnapshot() state.AirfieldStateSnapshot {
	return c.airfieldState.GetAirfieldStateSnapshot()
}

// GetPatternAircraft returns aircraft currently in the landing queue.
func (c *ATCController) GetPatternAircraft() []*state.AircraftState {
	return c.airfieldState.GetLandingQueueSnapshot()
}

// GetDepartureQueue returns aircraft currently in the departure queue,
// head-of-slice first (slot 1 = next to depart).
func (c *ATCController) GetDepartureQueue() []*state.AircraftState {
	return c.airfieldState.GetDepartureQueueSnapshot()
}

// isDepartureCall decides whether a "clear of the runway" call comes from a
// departure (meaning airborne) or an arrival (meaning vacated). The tower's own
// state decides first: taxi / hold-short / takeoff clearance = departure, any
// arrival phase = vacated. A flight the tower has no phase for (Whisper spelt
// the callsign differently, or it never called for taxi) is a departure when
// Tacview has it flying: 300 ft above the field and over 80 kt. An arrival
// calling clear is on the ground and slow.
func (c *ATCController) isDepartureCall(ac *state.AircraftState) bool {
	switch ac.Phase {
	case state.PhaseDeparting, state.PhaseHoldingShort, state.PhaseClearedTakeoff, state.PhaseAirborne:
		return true
	case state.PhaseInbound, state.PhaseSequenced, state.PhaseClearedLand, state.PhaseLanding,
		state.PhaseTaxiIn, state.PhaseGoAround, state.PhaseHolding:
		return false
	}
	if ac.TakeoffCleared {
		return true
	}
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	contact := c.lookupContact(ac.Callsign)
	if contact == nil || time.Since(contact.UpdatedAt) > 30*time.Second {
		return false
	}
	return contact.AltFt > float64(c.airfieldState.Airfield.ElevationFt)+300 && contact.SpeedKts > 80
}

// IsAircraftAirborne returns true if Tacview shows the aircraft above 500ft AGL and climbing.
func (c *ATCController) IsAircraftAirborne(callsign string) bool {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	for cs, contact := range c.allPositions {
		if !strings.EqualFold(cs, callsign) {
			continue
		}
		if time.Since(contact.UpdatedAt) > 30*time.Second {
			continue
		}
		if contact.AltFt > 500 && contact.VertSpeedFpm > 0 {
			return true
		}
	}
	return false
}

// HasRecentContact reports whether Tacview currently shows the callsign with a
// contact updated within maxAge. Unlike IsAircraftAirborne it says nothing
// about what the aircraft is doing — only whether it is still there — so
// Deckboss can tell "sitting on the cat" apart from "disconnected, respawned,
// or destroyed on deck", none of which produce a launch transition.
//
// Only meaningful while Tacview is actually feeding: with the feed down every
// callsign reads as absent, so callers must gate on IsTacviewActive.
func (c *ATCController) HasRecentContact(callsign string, maxAge time.Duration) bool {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	contact := c.lookupContact(callsign)
	return contact != nil && time.Since(contact.UpdatedAt) <= maxAge
}

// cvnHullNames are the supercarrier hull / class names DCS exports in the ACMI
// Name= field. Used to prefer the CVN over an LHA when a mission floats both.
var cvnHullNames = []string{
	"cvn", "lincoln", "stennis", "roosevelt", "washington", "vinson",
	"nimitz", "eisenhower", "truman", "forrestal",
}

// findCarrierContact locates the flat-top in Tacview.
//
// Matching on the contact's map key alone is not safe: the key is whatever
// UpdateAnyPosition was handed, and for ships DCS usually supplies the ACMI
// Group= label, which the ENTIRE strike group shares. A live Training 1 feed
// (verified 2026-08-06) exports, among others:
//
//	Group "Carrier strike group"     Name CVN_72       Sea+Watercraft+AircraftCarrier  hdg 358
//	Group "Carrier strike group-1"   Name LHA_Tarawa   Sea+Watercraft+AircraftCarrier  hdg 179
//	Group "Carrier strike group-2"   Name S-3B Tanker  Air+FixedWing
//	Group "Carrier strike group-10"  Name SH-60B       Air+Rotorcraft
//
// A "does the key contain 'carrier'" match therefore picks a coin-flip among
// the CVN, an amphib steaming the opposite leg of the box, a tanker, and a
// helo — and Go's random map iteration order means it can pick a different one
// on every call. That is what produced BRC readings 180° out: the Tarawa on
// 179 instead of the Lincoln on 358.
//
// So we match on the ACMI Type= (authoritative — only real flat-tops carry
// "AircraftCarrier") and break ties on the hull Name=, preferring the CVN.
// Within a tier the lowest key wins, so the answer is stable across calls
// rather than flip-flopping with map order. Name/group keyword matching
// survives as a last resort for feeds that don't export Type=, but excludes
// aircraft so a strike-group-labelled tanker can never stand in for the boat.
// All candidates are logged so future mismatches are debuggable from the JSONL
// trail. Caller must hold c.allPositionsMu (read).
func (c *ATCController) findCarrierContact() (callsign string, contact *TacviewContact, found bool) {
	return c.findCarrierContactNear(nil)
}

// findCarrierContactNear is findCarrierContact with a tie-break for missions
// that float more than one hull in the best tier. Foothold Syria exports both
// CVN-72 and CVN-74 Stennis; lowest-key-wins handed every pilot CVN-72's BRC,
// right for an Abe pilot and wrong for anyone recovering to Stennis. Given the
// caller's contact, the hull nearest the caller wins instead — the boat a pilot
// checks in to is the one they are flying toward. With ref nil the stable
// lowest-key answer stands. Caller must hold c.allPositionsMu (read).
func (c *ATCController) findCarrierContactNear(ref *TacviewContact) (callsign string, contact *TacviewContact, found bool) {
	type candidate struct {
		cs string
		ct *TacviewContact
	}
	// Tiers, best first: CVN hull → any flat-top → CVN-named non-aircraft →
	// strike-group label on a non-aircraft.
	var tiers [4][]candidate
	tierNames := [4]string{"CVN", "flat-top", "named", "group"}
	var candidates []string
	for cs, ct := range c.allPositions {
		if time.Since(ct.UpdatedAt) > 60*time.Second {
			continue
		}
		hay := strings.ToLower(cs + " " + ct.UnitName)
		isFlatTop := strings.Contains(ct.ObjType, "AircraftCarrier")
		isAircraft := strings.HasPrefix(ct.ObjType, "Air+")
		hasCVNName := matchesAny(hay, cvnHullNames)
		tier := -1
		switch {
		case isFlatTop && hasCVNName:
			tier = 0
		case isFlatTop:
			tier = 1
		case !isAircraft && hasCVNName:
			tier = 2
		case !isAircraft && strings.Contains(hay, "carrier"):
			tier = 3
		default:
			continue
		}
		tiers[tier] = append(tiers[tier], candidate{cs, ct})
		candidates = append(candidates, cs+"/"+ct.UnitName+" ["+tierNames[tier]+"]")
	}
	sort.Strings(candidates)
	for tier, group := range tiers {
		if len(group) == 0 {
			continue
		}
		sort.Slice(group, func(i, j int) bool { return group[i].cs < group[j].cs })
		best := group[0]
		if ref != nil && len(group) > 1 {
			refPt := orb.Point{ref.Lon, ref.Lat}
			bestNm := haversineNm(refPt, orb.Point{best.ct.Lon, best.ct.Lat})
			for _, cand := range group[1:] {
				if d := haversineNm(refPt, orb.Point{cand.ct.Lon, cand.ct.Lat}); d < bestNm {
					best, bestNm = cand, d
				}
			}
		}
		c.logCarrierChoice(best.cs, candidates, "carrier match ("+tierNames[tier]+")")
		return best.cs, best.ct, true
	}
	return "", nil, false
}

// matchesAny reports whether lower (already lowercased) contains any needle.
func matchesAny(lower string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(lower, n) {
			return true
		}
	}
	return false
}

// logCarrierChoice emits an info-level log only when the chosen carrier
// callsign changes since the last findCarrierContact call. Steady-state
// matches stay at debug level — keeps the signal-to-noise ratio sane
// under live ops where every Marshal/Deckboss intent resolves a carrier.
func (c *ATCController) logCarrierChoice(chosen string, candidates []string, msg string) {
	c.carrierChoiceMu.Lock()
	changed := chosen != c.lastCarrierChoice
	prev := c.lastCarrierChoice
	c.lastCarrierChoice = chosen
	c.carrierChoiceMu.Unlock()
	if changed {
		log.Info().Strs("candidates", candidates).Str("chosen", chosen).Str("prev", prev).Msg(msg + " (transition)")
		return
	}
	log.Debug().Strs("candidates", candidates).Str("chosen", chosen).Msg(msg)
}

// GetCarrierBRC returns the carrier's Base Recovery Course (bow direction) from
// Tacview. Returns -1 if carrier not found.
//
// HeadingDeg is returned as-is: Tacview's heading on the CVN points at the BOW.
// Re-verified against the live Training 1 feed 2026-08-06 — CVN_72's reported
// heading (358.3) matched its course over ground computed from 90 s of
// position samples (358.3) to a tenth of a degree. Do NOT reintroduce a +180
// inversion here; every 180°-out report so far has been findCarrierContact
// locking onto the wrong hull, not a bad heading.
func (c *ATCController) GetCarrierBRC() float64 {
	return c.GetCarrierBRCFor("")
}

// GetCarrierBRCFor is GetCarrierBRC for a caller: with more than one carrier in
// the best tier, the one nearest the caller's Tacview contact. An empty or
// unknown callsign behaves exactly like GetCarrierBRC. Degrees TRUE — pass the
// result through ToMagnetic before speaking it.
func (c *ATCController) GetCarrierBRCFor(callsign string) float64 {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	cs, contact, found := c.findCarrierContactNear(c.callerRefLocked(callsign))
	if !found {
		log.Info().Msg("GetCarrierBRC no match — returning -1")
		return -1
	}
	log.Info().Str("callsign", cs).Str("caller", callsign).Float64("heading", contact.HeadingDeg).Float64("dcsHeading", contact.DCSHeadingDeg).Msg("GetCarrierBRC matched")
	// The BRC pilots hear from DCS is off its own heading, not the true yaw.
	if contact.DCSHeadingDeg > 0 {
		return contact.DCSHeadingDeg
	}
	return contact.HeadingDeg
}

// callerRefLocked returns the caller's contact for a carrier tie-break, or nil
// when the callsign is empty, unknown, or not seen for a minute. Caller must
// hold allPositionsMu.
func (c *ATCController) callerRefLocked(callsign string) *TacviewContact {
	if callsign == "" {
		return nil
	}
	contact := c.lookupContact(callsign)
	if contact == nil || time.Since(contact.UpdatedAt) > 60*time.Second {
		return nil
	}
	return contact
}

// MagVar is the role airfield's magnetic variation, degrees, positive east.
func (c *ATCController) MagVar() float64 {
	if c.airfieldState == nil || c.airfieldState.Airfield == nil {
		return 0
	}
	return c.airfieldState.Airfield.MagVar
}

// SetMapGrid gives the controller DCS's own flat map: grid is the bearing from a
// to b on it. Call it before the controller is used.
func (c *ATCController) SetMapGrid(grid func(a, b orb.Point) float64) { c.mapGrid = grid }

// mapBearing is the bearing from a to b off the map grid, which is what DCS
// headings and the jet's own bearings use: up to 10 degrees from true north on
// Kola and Germany. ToMagnetic makes it what the pilot reads.
func (c *ATCController) mapBearing(a, b orb.Point) float64 {
	if c.mapGrid == nil {
		return bearingDegFromTo(a, b)
	}
	return c.mapGrid(a, b)
}

// ToMagnetic converts a map-grid (or true) bearing to magnetic with the role airfield's
// variation, normalised to [0, 360). Tacview headings and computed bearings are
// true, but pilots fly BRC, final bearing and radials magnetic — speaking the
// true value put the 2026-09-14 Syria BRC 5° off. A negative input is the
// "unknown" sentinel (GetCarrierBRC's -1) and is returned unchanged.
func (c *ATCController) ToMagnetic(trueDeg float64) float64 {
	if trueDeg < 0 {
		return trueDeg
	}
	m := math.Mod(trueDeg-c.MagVar(), 360)
	if m < 0 {
		m += 360
	}
	return m
}

// GetCarrierPosition returns the carrier lon/lat from Tacview.
func (c *ATCController) GetCarrierPosition() (lon, lat float64, found bool) {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	_, contact, ok := c.findCarrierContact()
	if !ok {
		return 0, 0, false
	}
	return contact.Lon, contact.Lat, true
}

// LookupCallerRelativeToCarrier returns the caller's angels (alt/1000), range
// to mother in nm, and map-grid bearing (mapBearing) FROM the carrier TO the caller. Used by
// Marshal to give a radar readback alongside stack assignment. Returns
// found=false if either Tacview contact or carrier position is unavailable.
func (c *ATCController) LookupCallerRelativeToCarrier(callsign string) (angels, distNm, bearingDeg int, found bool) {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	contact := c.lookupContact(callsign)
	if contact == nil || time.Since(contact.UpdatedAt) > 30*time.Second {
		return 0, 0, 0, false
	}
	_, carrier, carFound := c.findCarrierContactNear(contact)
	if !carFound {
		return 0, 0, 0, false
	}
	carrierPt := orb.Point{carrier.Lon, carrier.Lat}
	callerPt := orb.Point{contact.Lon, contact.Lat}
	angels = int(math.Round(contact.AltFt / 1000.0))
	if angels < 0 {
		angels = 0
	}
	distNm = int(math.Round(haversineNm(callerPt, carrierPt)))
	b := c.mapBearing(carrierPt, callerPt)
	bearingDeg = ((int(math.Round(b)) % 360) + 360) % 360
	return angels, distNm, bearingDeg, true
}

// CallerCarrierFix is LookupCallerRelativeToCarrier without the rounding, for the Marshal stack track: altitude in
// feet, range in nautical miles and map-grid bearing from the carrier. found is false when the caller or carrier is not
// on the scope (no Tacview position in the last 30 s).
func (c *ATCController) CallerCarrierFix(callsign string) (altFt, distNm, bearingDeg float64, found bool) {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	contact := c.lookupContact(callsign)
	if contact == nil || time.Since(contact.UpdatedAt) > 30*time.Second {
		return 0, 0, 0, false
	}
	_, carrier, carFound := c.findCarrierContactNear(contact)
	if !carFound {
		return 0, 0, 0, false
	}
	carrierPt := orb.Point{carrier.Lon, carrier.Lat}
	callerPt := orb.Point{contact.Lon, contact.Lat}
	b := math.Mod(c.mapBearing(carrierPt, callerPt)+360, 360)
	return contact.AltFt, haversineNm(callerPt, carrierPt), b, true
}

// CallerCarrierPosition is the latitude and longitude of the carrier nearest the caller, for the Marshal report's map.
func (c *ATCController) CallerCarrierPosition(callsign string) (lat, lon float64, ok bool) {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	contact := c.lookupContact(callsign)
	if contact == nil || time.Since(contact.UpdatedAt) > 30*time.Second {
		return 0, 0, false
	}
	_, carrier, found := c.findCarrierContactNear(contact)
	if !found {
		return 0, 0, false
	}
	return carrier.Lat, carrier.Lon, true
}

// AssignMarshalAngels picks the lowest unoccupied stack altitude in [minAngels, maxAngels].
// A slot is "occupied" if it appears in reservedAngels (already-assigned stack slots,
// passed in by the caller) or if Tacview shows any aircraft within 50nm of the carrier
// at that rounded altitude. Falls back to maxAngels when every slot is taken.
func (c *ATCController) AssignMarshalAngels(minAngels, maxAngels int, reservedAngels []int) int {
	return c.AssignMarshalAngelsShared(minAngels, maxAngels, reservedAngels, 1)
}

// AssignMarshalAngelsShared is AssignMarshalAngels where up to perAltitude stack
// entries may share an altitude (Case I: the CQ deck allows 4 flights at one
// angels). Tacview contacts at an altitude only block it beyond the stack's own
// jets there: more contacts than reservations means someone else is up there.
// perAltitude 1 is the one-jet-per-altitude rule.
func (c *ATCController) AssignMarshalAngelsShared(minAngels, maxAngels int, reservedAngels []int, perAltitude int) int {
	if minAngels > maxAngels {
		return maxAngels
	}
	if perAltitude < 1 {
		perAltitude = 1
	}
	reserved := make(map[int]int)
	for _, a := range reservedAngels {
		reserved[a]++
	}
	seen := make(map[int]int)
	if carLon, carLat, found := c.GetCarrierPosition(); found {
		carrierPt := orb.Point{carLon, carLat}
		c.allPositionsMu.RLock()
		for _, contact := range c.allPositions {
			if time.Since(contact.UpdatedAt) > 30*time.Second {
				continue
			}
			if haversineNm(orb.Point{contact.Lon, contact.Lat}, carrierPt) > 50 {
				continue
			}
			seen[int(math.Round(contact.AltFt/1000.0))]++
		}
		c.allPositionsMu.RUnlock()
	}
	for a := minAngels; a <= maxAngels; a++ {
		if reserved[a] < perAltitude && seen[a] <= reserved[a] {
			return a
		}
	}
	return maxAngels
}

// IsDeckClear returns true if no aircraft is flying close in at the carrier:
// in the groove, on a bolter or waving off. The carrier itself, its escorts and
// jets parked or taxiing on deck (slower than DeckFoulKts) don't count; they
// did before, so the deck was never clear and Marshal never gave Charlie
// (Day 2026-10-16).
func (c *ATCController) IsDeckClear() bool {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	carrierCS, carrier, found := c.findCarrierContact()
	if !found {
		return true // no carrier data — assume clear
	}
	carrierPt := orb.Point{carrier.Lon, carrier.Lat}
	for cs, contact := range c.allPositions {
		if cs == carrierCS || time.Since(contact.UpdatedAt) > 30*time.Second {
			continue
		}
		if contact.ObjType != "" && !strings.HasPrefix(contact.ObjType, "Air+") {
			continue // ships
		}
		if contact.SpeedKts < DeckFoulKts {
			continue // parked or taxiing on deck
		}
		dist := haversineNm(orb.Point{contact.Lon, contact.Lat}, carrierPt)
		if dist < 1.0 && contact.AltFt < 1000 {
			return false
		}
	}
	return true
}

// DeckFoulKts: below this a contact at the boat is on deck, not flying.
const DeckFoulKts = 60

// Deck geometry. A Nimitz/Ford hull is ~333m long, so anything Tacview reports
// within DeckRadiusNm of the carrier's own contact point and below DeckAltFt is
// sitting on (or immediately alongside) the boat. Generous on both axes — the
// carrier contact is a single point, deck spots are spread over the full hull,
// and DCS reports MSL so a deck spot reads ~60ft.
const (
	DeckRadiusNm = 0.20
	DeckAltFt    = 200
)

// DeckContact is one aircraft Tacview shows parked on the carrier deck.
type DeckContact struct {
	Callsign  string  `json:"callsign"`
	ForeAftNm float64 `json:"foreAftNm"` // + forward of carrier point, - aft
	RangeNm   float64 `json:"rangeNm"`
	AltFt     float64 `json:"altFt"`
}

// deckSpotLocked computes where a contact sits relative to the carrier: distance
// along the BRC axis (positive = forward toward the bow, negative = aft toward
// the round-down) plus total range, both nm. Caller must hold allPositionsMu.
func deckSpotLocked(contact *TacviewContact, carrierPt orb.Point, brc float64) (foreAftNm, rangeNm float64) {
	acPt := orb.Point{contact.Lon, contact.Lat}
	rangeNm = haversineNm(acPt, carrierPt)
	rel := (bearingDegFromTo(carrierPt, acPt) - brc) * math.Pi / 180
	return rangeNm * math.Cos(rel), rangeNm
}

// DeckSpotNm reports where an aircraft is sitting relative to the carrier.
// onDeck is true only when Tacview has a fresh contact that is within
// DeckRadiusNm of the boat and below DeckAltFt. Returns onDeck=false whenever
// the carrier or the caller can't be resolved — callers are expected to treat
// that as "unknown" and fall back, not as "not on deck".
func (c *ATCController) DeckSpotNm(callsign string) (foreAftNm, rangeNm float64, onDeck bool) {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	_, carrier, ok := c.findCarrierContact()
	if !ok {
		return 0, 0, false
	}
	contact := c.lookupContact(callsign)
	if contact == nil || time.Since(contact.UpdatedAt) > 30*time.Second {
		return 0, 0, false
	}
	carrierPt := orb.Point{carrier.Lon, carrier.Lat}
	foreAftNm, rangeNm = deckSpotLocked(contact, carrierPt, carrier.HeadingDeg)
	return foreAftNm, rangeNm, rangeNm <= DeckRadiusNm && contact.AltFt < DeckAltFt
}

// GetDeckContacts lists every aircraft Tacview currently shows on the carrier
// deck, nearest the bow first. Excludes the carrier itself.
func (c *ATCController) GetDeckContacts() []DeckContact {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	carrierCS, carrier, ok := c.findCarrierContact()
	if !ok {
		return nil
	}
	carrierPt := orb.Point{carrier.Lon, carrier.Lat}
	var out []DeckContact
	for cs, contact := range c.allPositions {
		if cs == carrierCS || time.Since(contact.UpdatedAt) > 30*time.Second {
			continue
		}
		if contact.AltFt >= DeckAltFt {
			continue
		}
		foreAft, rng := deckSpotLocked(contact, carrierPt, carrier.HeadingDeg)
		if rng > DeckRadiusNm {
			continue
		}
		out = append(out, DeckContact{Callsign: cs, ForeAftNm: foreAft, RangeNm: rng, AltFt: contact.AltFt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ForeAftNm > out[j].ForeAftNm })
	return out
}

// GetAirfieldState returns a snapshot of the airfield state for ATIS use.
func (c *ATCController) GetAirfieldState() state.AirfieldStateSnapshot {
	return c.airfieldState.GetAirfieldStateSnapshot()
}

// GetWindFrom returns wind direction in degrees magnetic.
func (c *ATCController) GetWindFrom() float64 {
	return c.airfieldState.GetWindFrom()
}

// GetWindKts returns wind speed in knots.
func (c *ATCController) GetWindKts() float64 {
	return c.airfieldState.GetWindKts()
}

// SetRecoveryCaseOverride pins the recovery case (0 hands it back to the
// weather) and returns the case before and after, re-evaluated against the
// live night flag.
func (c *ATCController) SetRecoveryCaseOverride(rc state.RecoveryCase) (old, current state.RecoveryCase) {
	old = c.airfieldState.GetRecoveryCase()
	c.airfieldState.SetRecoveryCaseOverride(rc)
	_, current = c.airfieldState.RefreshRecoveryCase(c.IsNight())
	return old, current
}

// GetRecoveryCaseOverride returns the pinned recovery case, or 0 for auto.
func (c *ATCController) GetRecoveryCaseOverride() state.RecoveryCase {
	return c.airfieldState.GetRecoveryCaseOverride()
}

// GetActiveRunway returns the current active runway designator.
func (c *ATCController) GetActiveRunway() string {
	return c.airfieldState.ActiveRunway
}

// GetWeatherState returns current ceiling and altimeter for marshal use.
func (c *ATCController) GetWeatherState() (ceilingFt float64, altimeterInHg float64) {
	return c.airfieldState.GetWeatherState()
}

// GetVisibilityNm returns current visibility in nautical miles.
func (c *ATCController) GetVisibilityNm() float64 {
	return c.airfieldState.GetVisibilityNm()
}

// SetSunAtCarrier makes IsNight judge day/night at the carrier's position
// (when Tacview has one) rather than at the role's airfield.
func (c *ATCController) SetSunAtCarrier(on bool) { c.sunAtCarrier.Store(on) }

// sunPosition is where IsNight looks at the sun: the carrier for carrier
// roles when Tacview shows one, else the airfield centre.
func (c *ATCController) sunPosition() (lat, lon float64, ok bool) {
	if c.sunAtCarrier.Load() {
		if lon, lat, found := c.GetCarrierPosition(); found {
			return lat, lon, true
		}
	}
	if c.airfieldState == nil || c.airfieldState.Airfield == nil {
		return 0, 0, false
	}
	ctr := c.airfieldState.Airfield.Center
	if ctr[0] == 0 && ctr[1] == 0 {
		return 0, 0, false
	}
	return ctr[1], ctr[0], true
}

// IsNight reports night from the sun at the mission time: from 30 minutes
// after sunset to 30 minutes before sunrise (the Case III rule), at the
// carrier or the airfield. Tacview's mission time is UTC (checked on Kola
// 2026-12-20: a 21:30 local start reads 18:30Z). Before 2026-12-20 this was a
// fixed 18:00-06:00 window at the Gulf's UTC offset, which called Case One in
// the dark on Kola in winter. Falls back to the persisted state.IsNight flag
// (--static-night) when Tacview hasn't synced a mission time yet.
func (c *ATCController) IsNight() bool {
	if mt, ok := c.GetMissionTime(); ok {
		if lat, lon, ok := c.sunPosition(); ok {
			return sun.IsNight(mt, lat, lon)
		}
	}
	return c.airfieldState.GetIsNight()
}

// GetRecoveryCase returns the current carrier recovery case from state.
func (c *ATCController) GetRecoveryCase() state.RecoveryCase {
	return c.airfieldState.GetRecoveryCase()
}

// RefreshRecoveryCase recomputes the recovery case using the live night flag
// (mission-time-aware) and current ceiling/visibility. Returns previous and
// new values so the Marshal loop can detect transitions.
func (c *ATCController) RefreshRecoveryCase() (old, current state.RecoveryCase) {
	return c.airfieldState.RefreshRecoveryCase(c.IsNight())
}

// TacviewContactCount returns the number of active air contacts from Tacview.
func (c *ATCController) TacviewContactCount() int {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	count := 0
	for _, contact := range c.allPositions {
		if time.Since(contact.UpdatedAt) < 30*time.Second {
			count++
		}
	}
	return count
}

// IsTacviewActive returns true if we have fresh position data for any aircraft.
func (c *ATCController) IsTacviewActive() bool {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	for _, contact := range c.allPositions {
		if time.Since(contact.UpdatedAt) < 30*time.Second {
			return true
		}
	}
	return false
}

// GetAircraftDistanceNm returns the distance of a callsign from the field center, or -1 if unknown.
func (c *ATCController) GetAircraftDistanceNm(callsign string) float64 {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	if contact := c.lookupContact(callsign); contact != nil {
		if time.Since(contact.UpdatedAt) < 30*time.Second {
			return haversineNm(orb.Point{contact.Lon, contact.Lat}, c.airfieldState.Airfield.Center)
		}
	}
	return -1
}

// detectAircraftPhase returns the detected flight phase based on Tacview data.
// Returns: "departing", "inbound", "pattern", "taxiing", "holding", ""
func detectAircraftPhase(c *TacviewContact, fieldCenter orb.Point, fieldElevFt float64) string {
	dist := haversineNm(orb.Point{c.Lon, c.Lat}, fieldCenter)
	aglFt := c.AltFt - fieldElevFt

	// Taxiing — on ground, slow
	if aglFt < 100 && c.SpeedKts < 60 {
		return "taxiing"
	}
	// Departing — low altitude, climbing, near field
	if dist < 15 && aglFt < 3000 && c.VertSpeedFpm > 300 && c.SpeedKts > 80 {
		return "departing"
	}
	// In pattern — close to field, low alt, not climbing fast
	if dist < 8 && aglFt < 2500 && math.Abs(c.VertSpeedFpm) < 1000 {
		return "pattern"
	}
	// Inbound — descending toward field
	if dist < 40 && dist > 5 && c.VertSpeedFpm < -200 {
		return "inbound"
	}
	// Holding — slow, relatively level, not approaching
	if dist > 5 && dist < 30 && math.Abs(c.VertSpeedFpm) < 200 && c.SpeedKts < 250 {
		return "holding"
	}
	return ""
}

// recordIntentMiss appends an unrecognized transmission to the ring buffer,
// bumps the lifetime counter, and writes a warn-level log line so the silent
// fall-through is visible without dashboard access. Callsign may be empty.
func (c *ATCController) recordIntentMiss(callsign, raw string) {
	if raw == "" {
		return
	}
	miss := IntentMiss{At: time.Now(), Callsign: callsign, Raw: raw}
	c.intentMissMu.Lock()
	c.intentMisses = append(c.intentMisses, miss)
	if len(c.intentMisses) > intentMissBufferSize {
		c.intentMisses = c.intentMisses[len(c.intentMisses)-intentMissBufferSize:]
	}
	c.intentMissCount++
	count := c.intentMissCount
	c.intentMissMu.Unlock()
	log.Warn().
		Str("airfield", c.airfieldState.Airfield.ICAO).
		Str("callsign", callsign).
		Str("raw", raw).
		Int64("total", count).
		Msg("intent miss — pilot transmission not recognized")
}

// GetIntentMisses returns a copy of the recent unrecognized transmissions
// (newest last) along with the lifetime miss count.
func (c *ATCController) GetIntentMisses() ([]IntentMiss, int64) {
	c.intentMissMu.Lock()
	defer c.intentMissMu.Unlock()
	out := make([]IntentMiss, len(c.intentMisses))
	copy(out, c.intentMisses)
	return out, c.intentMissCount
}

// haversineNm returns great-circle distance in nm between two [lon,lat] points.
func haversineNm(a, b orb.Point) float64 {
	const R = 3440.065
	lat1 := a[1] * math.Pi / 180
	lat2 := b[1] * math.Pi / 180
	dLat := (b[1] - a[1]) * math.Pi / 180
	dLon := (b[0] - a[0]) * math.Pi / 180
	x := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * R * math.Atan2(math.Sqrt(x), math.Sqrt(1-x))
}

// bearingDegFromTo returns the initial true bearing in degrees from point a
// to point b. Output is normalized to [0, 360). Both points are [lon, lat].
func bearingDegFromTo(a, b orb.Point) float64 {
	lat1 := a[1] * math.Pi / 180
	lat2 := b[1] * math.Pi / 180
	dLon := (b[0] - a[0]) * math.Pi / 180
	y := math.Sin(dLon) * math.Cos(lat2)
	x := math.Cos(lat1)*math.Sin(lat2) - math.Sin(lat1)*math.Cos(lat2)*math.Cos(dLon)
	deg := math.Atan2(y, x) * 180 / math.Pi
	if deg < 0 {
		deg += 360
	}
	return deg
}
