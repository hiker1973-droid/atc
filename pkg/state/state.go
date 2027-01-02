// Package state implements the ATC state machine for aircraft and airfields.
package state

import (
	"math"
	"sort"
	"sync"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/paulmach/orb"
)

// ── Distance helpers ──────────────────────────────────────────────────────────

const earthRadiusNm = 3440.065

// distanceNm returns the great-circle distance in nautical miles between two
// [lon, lat] points using the haversine formula.
func distanceNm(a, b orb.Point) float64 {
	lat1 := a[1] * math.Pi / 180
	lat2 := b[1] * math.Pi / 180
	dLat := (b[1] - a[1]) * math.Pi / 180
	dLon := (b[0] - a[0]) * math.Pi / 180
	x := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadiusNm * math.Atan2(math.Sqrt(x), math.Sqrt(1-x))
}

// InboundResult is a tracked inbound aircraft with its current distance to the field.
type InboundResult struct {
	Aircraft   *AircraftState
	DistanceNm float64
}

// ── Aircraft phase ────────────────────────────────────────────────────────────

// AircraftPhase is the ATC phase of flight for a tracked aircraft.
type AircraftPhase int

const (
	PhaseUnknown        AircraftPhase = iota
	PhaseInbound                      // Pilot called inbound; not yet sequenced
	PhaseSequenced                    // Given sequence number
	PhaseClearedLand                  // Cleared to land
	PhaseLanding                      // On short final
	PhaseTaxiIn                       // Landed; taxiing in
	PhaseDeparting                    // Taxi clearance issued; awaiting takeoff clearance
	PhaseHoldingShort                 // Pilot called holding short — ready for takeoff clearance
	PhaseClearedTakeoff               // Cleared for takeoff
	PhaseAirborne                     // Departed; handoff complete
	PhaseGoAround                     // Executing go-around
	PhaseHolding                      // Told to hold / extend
)

// isInboundPhase returns true for phases where an aircraft is approaching to land.
func isInboundPhase(p AircraftPhase) bool {
	switch p {
	case PhaseInbound, PhaseSequenced, PhaseClearedLand, PhaseLanding, PhaseGoAround, PhaseHolding:
		return true
	}
	return false
}

// isDeparturePhase returns true for phases where an aircraft is departing.
func isDeparturePhase(p AircraftPhase) bool {
	switch p {
	case PhaseDeparting, PhaseClearedTakeoff:
		return true
	}
	return false
}

// ── AircraftState ─────────────────────────────────────────────────────────────

// AircraftState tracks ATC state for a single aircraft.
type AircraftState struct {
	// Callsign is the pilot's stated callsign (e.g. "Raider 3-1")
	Callsign string
	// Airframe is the stated aircraft type (e.g. "Hornet")
	Airframe string
	// Phase is the current ATC phase
	Phase AircraftPhase
	// SequenceNumber is the landing sequence (1 = next to land, 0 = unassigned)
	SequenceNumber int
	// LastPosition is the last known position from telemetry [lon, lat]
	LastPosition orb.Point
	// LastAltFt is the last known altitude in feet MSL
	LastAltFt float64
	// LastSpeedKts is the last known indicated airspeed in knots
	LastSpeedKts float64
	// PositionUpdatedAt is when LastPosition was last set from telemetry
	PositionUpdatedAt time.Time
	// HoldingShort tracks if pilot has called holding short (required before proactive T/O clearance)
	HoldingShort bool
	// TakeoffCleared tracks if proactive takeoff clearance has been issued
	TakeoffCleared bool
	// SpeedWarned tracks if a speed warning has been issued this approach
	SpeedWarned bool
	// SpeedWarnedAt tracks when speed warning was last issued (60s cooldown)
	SpeedWarnedAt time.Time
	// LastContact is when the aircraft last transmitted on radio
	LastContact time.Time
	// Runway is the assigned runway designator (e.g. "27")
	Runway string
	// Emergency is set once the aircraft declared an emergency; EmergencyRunway
	// is the runway end it asked for then ("09"), "" for the active.
	Emergency       bool
	EmergencyRunway string
	// FuelState is the pilot's stated fuel in decimal (e.g. 5.2 = 5200 lbs)
	FuelState float64
	// GoAroundWarned tracks whether a proactive go-around has been issued
	GoAroundWarned bool
	// AnnouncedQueuePos tracks whether this aircraft has already been told
	// its sequence number on a hold response. Used by the controller's
	// queue-position suffix to avoid re-announcing on every retry.
	AnnouncedQueuePos bool
	// WheelsChecked tracks whether the mandatory military wheels-down check has
	// gone out on this approach. USA/USAF/USN controllers issue it once per
	// approach, day or night, unless the pilot already reported gear down. Set
	// when a base ack or landing clearance carries the check; cleared by
	// EnqueueLanding so a go-around and re-entry gets a fresh check.
	WheelsChecked bool
	// AutoReleaseAt is the wall-clock time after which the LUAW auto-release
	// path is eligible to fire ClearedForTakeoff for this aircraft. Set by
	// handleHoldingShortRequest on the no-traffic path; zero = not awaiting.
	AutoReleaseAt time.Time
	// LandingClearedAt is when this aircraft was last given a landing or
	// option clearance; zero = never. Arms the runway-vacate chase.
	LandingClearedAt time.Time
	// GroundSlowSince is when Tacview first showed the aircraft on the field
	// at taxi speed after that clearance; zero while airborne or rolling fast.
	GroundSlowSince time.Time
	// RunwayChased is set once "report clear of the runway" has gone out for
	// the current landing clearance, so it is asked once per landing.
	RunwayChased bool
}

// HasPosition returns true if this aircraft has a fresh telemetry position
// (updated within the last 30 seconds).
func (a *AircraftState) HasPosition() bool {
	return !a.PositionUpdatedAt.IsZero() && time.Since(a.PositionUpdatedAt) < 30*time.Second
}

// ── FlightMode ────────────────────────────────────────────────────────────────

// FlightMode indicates the current operating mode based on weather and time.
type FlightMode int

const (
	ModeVFR FlightMode = iota // VFR — overhead break
	ModeIFR                   // IFR — straight-in (night, IMC, or low vis)
)

// ── RecoveryCase ──────────────────────────────────────────────────────────────

// RecoveryCase classifies carrier-recovery procedure per ceiling/visibility/night.
type RecoveryCase int

const (
	CaseOne   RecoveryCase = 1 // VMC daytime — overhead break / visual
	CaseTwo   RecoveryCase = 2 // marginal VMC daytime — CCA until visual at 5–10 nm
	CaseThree RecoveryCase = 3 // IMC or any night recovery — full marshal + CV-1
)

// ComputeRecoveryCase derives the recovery case from ceiling (ft), visibility (nm),
// and night flag. Night forces Case III regardless of weather. Zero/negative
// ceiling or vis is treated as "unrestricted" (Case I). Matches the launcher
// dashboard heuristic but adds night handling and a visibility floor.
func ComputeRecoveryCase(ceilingFt, visNm float64, isNight bool) RecoveryCase {
	switch {
	case isNight:
		return CaseThree
	case ceilingFt > 0 && ceilingFt < 1000:
		return CaseThree
	case visNm > 0 && visNm < 5:
		return CaseThree
	case ceilingFt > 0 && ceilingFt < 3000:
		return CaseTwo
	default:
		return CaseOne
	}
}

// ── AirfieldState ─────────────────────────────────────────────────────────────

// AirfieldState tracks the full ATC picture for one airfield.
type AirfieldState struct {
	mu sync.RWMutex

	Airfield *airfield.Airfield

	ActiveRunway     string
	WindFromMag      float64
	WindKts          float64
	AltimeterInHg    float64
	VisibilityNm     float64
	WeatherUpdatedAt time.Time
	FlightMode       FlightMode
	RecoveryCase     RecoveryCase
	CaseOverride     RecoveryCase // 0 = auto (weather/night decide); set from the launcher dashboard
	CeilingFt        float64
	IsNight          bool

	LandingQueue   []*AircraftState
	DepartureQueue []*AircraftState

	// LastDepartureClearedAt is the wall-clock time of the most recent
	// successful ClearForTakeoff. Used by the controller to enforce
	// per-airfield departure spacing — see DepartureSpacingSec.
	LastDepartureClearedAt time.Time
	// DepartureExtra, when set, is extra spacing after callsign's takeoff
	// clearance: a multi-ship flight holds the next departure longer
	// (controller flight.go). Called with s.mu held.
	DepartureExtra func(callsign string) time.Duration

	// Runway rotation
	RotationEnabled bool      // when true, runway selection is time-driven, not wind-driven
	RotationAnchor  time.Time // start of slot 0; slots advance every airfield.RotationSlotDuration

	// CalmRotationKts: with time rotation off, a wind below this many knots is
	// too light to pick a runway, so the wall-clock CalmRunway is used instead.
	// 0 = always by wind. calmSlot is the slot last applied (-1 = none yet), so
	// a dashboard pick holds until the next slot rather than the next tick.
	CalmRotationKts float64
	calmSlot        int64

	// RotationHeldBy names a jet the clock's runway change is waiting for
	// ("" = none): see rotationHold.
	RotationHeldBy string

	tracked map[string]*AircraftState
}

// NewAirfieldState creates an ATC state manager for the given airfield.
// Runway rotation is enabled by default and anchored at process start.
func NewAirfieldState(af *airfield.Airfield) *AirfieldState {
	now := time.Now()
	s := &AirfieldState{
		Airfield:        af,
		AltimeterInHg:   29.92,
		VisibilityNm:    10,
		RotationEnabled: true,
		RotationAnchor:  now,
		calmSlot:        -1,
		tracked:         make(map[string]*AircraftState),
	}
	s.ActiveRunway = af.RotationRunway(now, s.RotationAnchor).Designator
	return s
}

// DisableRunwayRotation turns off time-based rotation and reverts the active
// runway to wind-driven selection. Used by the --runway-rotation=false flag.
func (s *AirfieldState) DisableRunwayRotation() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.RotationEnabled = false
	s.ActiveRunway = s.windRunway(time.Now(), s.WindFromMag, s.WindKts).Designator
}

// SetCalmRotation turns on light-wind rotation below kts (0 = off) and
// re-picks the runway. Used by --runway-calm-kts with --runway-rotation=false.
func (s *AirfieldState) SetCalmRotation(kts float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.CalmRotationKts = kts
	if !s.RotationEnabled {
		s.ActiveRunway = s.windRunway(time.Now(), s.WindFromMag, s.WindKts).Designator
	}
}

// calm reports whether light-wind rotation picks the runway. Caller holds s.mu.
func (s *AirfieldState) calm(windKts float64) bool {
	return !s.RotationEnabled && s.CalmRotationKts > 0 && windKts < s.CalmRotationKts
}

// Night 2026-10-25 13:59-14:03: Senaki cleared Raider 319 to taxi to 09, the
// light-wind slot rolled to 27 at 14:00 while he taxied, and he was lined up
// and cleared for takeoff on 27 from the 09 hold short (operator: "yes fix
// the runway rotation"). A runway the clock picks - the time rotation, or the
// light-wind one - now waits while a jet is using the field; a real wind
// change still moves it at once.

// rotationHoldPhases are the phases a runway change would catch a jet in:
// taxiing out, holding short, cleared for takeoff, or inbound to land.
var rotationHoldPhases = map[AircraftPhase]bool{
	PhaseDeparting: true, PhaseHoldingShort: true, PhaseClearedTakeoff: true,
	PhaseInbound: true, PhaseSequenced: true, PhaseClearedLand: true, PhaseLanding: true,
	PhaseGoAround: true, PhaseHolding: true,
}

// rotationHoldFor is how long since a jet's last call it still holds the
// runway; one that went quiet (left, or a missed handoff) stops holding it.
const rotationHoldFor = 15 * time.Minute

// rotationHold names a jet that a clock-driven runway change must wait for,
// or "". Caller holds s.mu.
func (s *AirfieldState) rotationHold(now time.Time) string {
	for cs, ac := range s.tracked {
		if rotationHoldPhases[ac.Phase] && (now.Sub(ac.LastContact) < rotationHoldFor ||
			(!ac.PositionUpdatedAt.IsZero() && now.Sub(ac.PositionUpdatedAt) < 2*time.Minute)) {
			return cs
		}
	}
	return ""
}

// RotationHold names the jet a due runway change is waiting for, or "".
func (s *AirfieldState) RotationHold() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.RotationHeldBy
}

// rotationDriven: the clock picks the runway now, not the wind.
func (s *AirfieldState) rotationDriven(windKts float64) bool {
	return s.RotationEnabled || s.calm(windKts)
}

// windRunway is the runway with time rotation off: into wind, or the
// wall-clock CalmRunway when the wind is light. Caller holds s.mu.
func (s *AirfieldState) windRunway(now time.Time, windFromMag, windKts float64) airfield.Runway {
	if s.calm(windKts) {
		s.calmSlot = airfield.CalmSlot(now)
		return s.Airfield.CalmRunway(now)
	}
	s.calmSlot = -1
	return s.Airfield.ActiveRunway(windFromMag, windKts)
}

// RotateRunwayIfDue recomputes the rotation-driven active runway and updates
// state if the slot has rolled since the last call. Returns the new and
// previous designators (equal if no change) so the caller can log transitions.
// No-op when rotation is disabled.
func (s *AirfieldState) RotateRunwayIfDue() (from, to string, changed bool) {
	return s.rotateRunwayIfDue(time.Now())
}

func (s *AirfieldState) rotateRunwayIfDue(now time.Time) (from, to string, changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.calm(s.WindKts) {
		// Only on a slot roll, so a dashboard pick holds until then.
		if airfield.CalmSlot(now) == s.calmSlot {
			return s.ActiveRunway, s.ActiveRunway, false
		}
		if s.Airfield.CalmRunway(now).Designator != s.ActiveRunway {
			if s.RotationHeldBy = s.rotationHold(now); s.RotationHeldBy != "" {
				return s.ActiveRunway, s.ActiveRunway, false // the slot is applied once the field is clear
			}
		}
		s.RotationHeldBy = ""
		from = s.ActiveRunway
		s.ActiveRunway = s.windRunway(now, s.WindFromMag, s.WindKts).Designator
		return from, s.ActiveRunway, from != s.ActiveRunway
	}
	if !s.RotationEnabled {
		s.RotationHeldBy = ""
		return s.ActiveRunway, s.ActiveRunway, false
	}
	rwy := s.Airfield.RotationRunway(now, s.RotationAnchor).Designator
	if rwy == s.ActiveRunway {
		s.RotationHeldBy = ""
		return s.ActiveRunway, s.ActiveRunway, false
	}
	if s.RotationHeldBy = s.rotationHold(now); s.RotationHeldBy != "" {
		return s.ActiveRunway, s.ActiveRunway, false
	}
	from = s.ActiveRunway
	s.ActiveRunway = rwy
	return from, rwy, true
}

// UpdateWeather refreshes wind and altimeter. windFromTrue is in degrees true;
// MagVar is applied internally to derive the magnetic direction.
func (s *AirfieldState) UpdateWeather(windFromTrue, windKts, altimeterInHg, visNm float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	windFromMag := windFromTrue - s.Airfield.MagVar
	if windFromMag < 0 {
		windFromMag += 360
	}
	s.WindFromMag = windFromMag
	s.WindKts = windKts
	s.AltimeterInHg = altimeterInHg
	s.VisibilityNm = visNm
	s.WeatherUpdatedAt = time.Now()
	var activeRwy airfield.Runway
	prevSlot := s.calmSlot
	if s.RotationEnabled {
		activeRwy = s.Airfield.RotationRunway(s.WeatherUpdatedAt, s.RotationAnchor)
	} else {
		activeRwy = s.windRunway(s.WeatherUpdatedAt, windFromMag, windKts)
	}
	if activeRwy.Designator != s.ActiveRunway {
		if s.rotationDriven(windKts) && s.ActiveRunway != "" {
			if s.RotationHeldBy = s.rotationHold(s.WeatherUpdatedAt); s.RotationHeldBy != "" {
				s.calmSlot = prevSlot // RotateRunwayIfDue applies it once the field is clear
				return
			}
		}
		s.ActiveRunway = activeRwy.Designator
	}
}

// UpdatePosition updates the telemetry position and speed for a known aircraft.
// Only updates aircraft already tracked by ATC (i.e. that have checked in).
// position is [lon, lat]; altFt is MSL altitude in feet.
func (s *AirfieldState) UpdatePosition(callsign string, position orb.Point, altFt, speedKts float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ac, ok := s.tracked[callsign]
	if !ok {
		return // Not a tracked aircraft — ignore
	}
	ac.LastPosition = position
	ac.LastAltFt = altFt
	ac.LastSpeedKts = speedKts
	ac.PositionUpdatedAt = time.Now()
}

// ── Deckboss State ───────────────────────────────────────────────────────────

// CatStatus tracks the state of a single catapult.
type CatStatus int

const (
	CatFree    CatStatus = iota // available
	CatTaxying                  // aircraft taxying to cat
	CatTension                  // under tension
	CatLaunched                 // launched, clearing
)

// CatState tracks one catapult.
type CatState struct {
	Number    int
	Status    CatStatus
	Callsign  string    // aircraft assigned
	UpdatedAt time.Time
}

// DeckbossState manages the carrier deck — cats and conga line.
type DeckbossState struct {
	mu            sync.Mutex
	Cats          [4]*CatState         // cats 1-4
	CongaLine     []string             // callsigns waiting in order
	congaJoinedAt map[string]time.Time // when each queued callsign joined
}

// NewDeckbossState creates a fresh deckboss state with all cats free.
func NewDeckbossState() *DeckbossState {
	ds := &DeckbossState{congaJoinedAt: map[string]time.Time{}}
	for i := 0; i < 4; i++ {
		ds.Cats[i] = &CatState{Number: i + 1, Status: CatFree}
	}
	return ds
}

// AssignCat finds the first free cat and assigns the callsign.
// Returns cat number (1-4) or 0 if all cats are busy.
//
// Idempotent per callsign, like AssignCatPreferred: a pilot who re-checks in
// gets their existing cat back rather than a second slot. Repeat §1 calls are
// routine — the pilot doesn't hear the reply, or STT delivers the same TX
// twice — and before this guard each repeat burned another slot and orphaned
// the previous one, so a few repeats left the deck reporting "all cats
// engaged" with nothing actually sitting on a cat.
func (ds *DeckbossState) AssignCat(callsign string) int {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	return ds.assignCatLocked(callsign)
}

// assignCatLocked is AssignCat without the lock, for composing multi-step deck
// updates that must land atomically. Caller holds ds.mu.
func (ds *DeckbossState) assignCatLocked(callsign string) int {
	for _, cat := range ds.Cats {
		if cat.Callsign == callsign {
			return cat.Number
		}
	}
	for _, cat := range ds.Cats {
		if cat.Status == CatFree {
			cat.Status = CatTaxying
			cat.Callsign = callsign
			cat.UpdatedAt = time.Now()
			return cat.Number
		}
	}
	return 0
}

// AssignCatPreferred assigns a cat, preferring the bow pair (1, 2) when
// preferBow is true and the waist pair (3, 4) otherwise. Falls through to the
// other pair when the preferred one is full, so a busy deck still gets a cat
// rather than being pushed into the conga. Returns 0 if all four are occupied.
//
// Idempotent per callsign, same as AssignCat: a callsign that already holds a
// cat gets the same number back instead of a second slot, so a repeated
// check-in call can't corrupt deck state.
func (ds *DeckbossState) AssignCatPreferred(callsign string, preferBow bool) int {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	for _, cat := range ds.Cats {
		if cat.Callsign == callsign {
			return cat.Number
		}
	}
	bow, waist := [2]int{1, 2}, [2]int{3, 4}
	order := [2][2]int{bow, waist}
	if !preferBow {
		order = [2][2]int{waist, bow}
	}
	for _, group := range order {
		for _, n := range group {
			cat := ds.Cats[n-1]
			if cat.Status == CatFree {
				cat.Status = CatTaxying
				cat.Callsign = callsign
				cat.UpdatedAt = time.Now()
				return cat.Number
			}
		}
	}
	return 0
}

// SetCatStatus updates the status of a cat by number.
func (ds *DeckbossState) SetCatStatus(catNum int, status CatStatus) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	if catNum < 1 || catNum > 4 {
		return
	}
	ds.Cats[catNum-1].Status = status
	ds.Cats[catNum-1].UpdatedAt = time.Now()
}

// FreeCat frees every cat held by the callsign and clears it. Returns the
// lowest freed cat number, or 0 if the callsign held none.
//
// Releases all matches rather than the first: a single callsign should never
// hold two slots now that both assign paths are idempotent, but a release that
// only cleared one slot is what made the old double-assign permanent, and this
// is the cheap belt-and-braces against any future path that assigns without
// the guard.
func (ds *DeckbossState) FreeCat(callsign string) int {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	return ds.freeCatLocked(callsign)
}

// freeCatLocked is FreeCat without the lock. Caller holds ds.mu.
func (ds *DeckbossState) freeCatLocked(callsign string) int {
	first := 0
	for _, cat := range ds.Cats {
		if cat.Callsign == callsign {
			if first == 0 {
				first = cat.Number
			}
			cat.Status = CatFree
			cat.Callsign = ""
			cat.UpdatedAt = time.Now()
		}
	}
	return first
}

// ReleaseAndPullNext frees every slot held by callsign and, when the conga
// line has someone waiting, moves the head of the line straight onto a cat.
//
// Both halves happen under one lock. Done as separate FreeCat + DequeueConga +
// AssignCat calls, a §1 check-in landing in the gap can take the slot that was
// just freed, leaving the pulled aircraft off both the cats and the line.
//
// Returns the freed cat number (0 if the callsign held no slot), the callsign
// pulled off the conga ("" if nobody was waiting or no cat came free), and the
// cat that aircraft was actually given — which is not necessarily the freed
// one on a partially spotted deck.
func (ds *DeckbossState) ReleaseAndPullNext(callsign string) (freed int, next string, nextCat int) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	freed = ds.freeCatLocked(callsign)
	if freed == 0 || len(ds.CongaLine) == 0 {
		return freed, "", 0
	}
	candidate := ds.CongaLine[0]
	nextCat = ds.assignCatLocked(candidate)
	if nextCat == 0 {
		// No cat came free after all — leave them at the head of the line.
		return freed, "", 0
	}
	ds.CongaLine = ds.CongaLine[1:]
	delete(ds.congaJoinedAt, candidate)
	return freed, candidate, nextCat
}

// GetCatByCallsign returns the cat number for a callsign, or 0 if not found.
func (ds *DeckbossState) GetCatByCallsign(callsign string) int {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	for _, cat := range ds.Cats {
		if cat.Callsign == callsign {
			return cat.Number
		}
	}
	return 0
}

// AllCatsBusy returns true if all 4 cats are occupied.
func (ds *DeckbossState) AllCatsBusy() bool {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	for _, cat := range ds.Cats {
		if cat.Status == CatFree {
			return false
		}
	}
	return true
}

// CongaCapacity caps the conga line. Past this Deckboss tells the caller the
// deck is full and to hold clear of the bow (§1d) instead of growing a queue
// it will never work through.
const CongaCapacity = 6

// CongaResult reports the outcome of an EnqueueConga call.
type CongaResult int

const (
	CongaQueued  CongaResult = iota // newly added to the line
	CongaAlready                    // callsign was already waiting
	CongaFull                       // line is at CongaCapacity
)

// EnqueueConga adds a callsign to the conga line. Returns the caller's 1-based
// position along with whether they were newly queued, already in line, or
// refused because the line is full (position 0).
func (ds *DeckbossState) EnqueueConga(callsign string) (int, CongaResult) {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	for i, cs := range ds.CongaLine {
		if cs == callsign {
			return i + 1, CongaAlready
		}
	}
	if len(ds.CongaLine) >= CongaCapacity {
		return 0, CongaFull
	}
	ds.CongaLine = append(ds.CongaLine, callsign)
	ds.congaJoinedAt[callsign] = time.Now()
	return len(ds.CongaLine), CongaQueued
}

// DequeueConga removes and returns the next callsign from the conga line.
func (ds *DeckbossState) DequeueConga() string {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	if len(ds.CongaLine) == 0 {
		return ""
	}
	next := ds.CongaLine[0]
	ds.CongaLine = ds.CongaLine[1:]
	delete(ds.congaJoinedAt, next)
	return next
}

// CongaWaitingSince returns the callsigns that have been queued for at least
// minAge. Deckboss uses it to pick candidates for a liveness check without
// holding the deck lock across a controller call.
func (ds *DeckbossState) CongaWaitingSince(minAge time.Duration) []string {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	var out []string
	for _, cs := range ds.CongaLine {
		if joined, ok := ds.congaJoinedAt[cs]; ok && time.Since(joined) >= minAge {
			out = append(out, cs)
		}
	}
	return out
}

// RemoveFromConga drops a callsign from the conga line. Reports whether it was
// there. Used to evict pilots who left the server while queued — otherwise
// they keep their place and get handed a cat they will never taxi to.
func (ds *DeckbossState) RemoveFromConga(callsign string) bool {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	for i, cs := range ds.CongaLine {
		if cs == callsign {
			ds.CongaLine = append(ds.CongaLine[:i], ds.CongaLine[i+1:]...)
			delete(ds.congaJoinedAt, callsign)
			return true
		}
	}
	return false
}

// CongaLen returns the number of aircraft waiting in the conga line.
func (ds *DeckbossState) CongaLen() int {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	return len(ds.CongaLine)
}

// ── Deckboss State ───────────────────────────────────────────────────────────

// CatStatus tracks a single catapult.
type MarshalAircraft struct {
	Callsign       string
	Position       int     // 1 = #1, 2 = #2, etc
	Angels         int     // assigned stack altitude
	FuelState      float64
	Phase          string  // "inbound", "holding", "charlie", "commencing", "initial", "pushing"
	UpdatedAt      time.Time
	// Case 3 holding fields. Zero values when assigned under Case 1/2.
	AssignedRadial int       // 0-359, holding radial from CV TACAN (reciprocal of BRC)
	EAT            time.Time // expected approach time — when this aircraft commences
	// Wingmen are the jets that checked in "holding hands" with this lead:
	// one stack slot, one Charlie, and the lead speaks for the section.
	Wingmen []string
}

// MarshalStack manages the carrier recovery stack.
type MarshalStack struct {
	mu       sync.Mutex
	aircraft map[string]*MarshalAircraft // callsign → aircraft
	DeckClear bool
}

// NewMarshalStack creates a new marshal stack.
func NewMarshalStack() *MarshalStack {
	return &MarshalStack{aircraft: make(map[string]*MarshalAircraft)}
}

// StackAngels returns the assigned angels for a given position.
// Position 1 = angels 6, increments by 1000ft per position up to angels 12.
func StackAngels(position int) int {
	angels := 5 + position // pos 1 = 6, pos 2 = 7, etc
	if angels > 12 {
		angels = 12
	}
	return angels
}

// MarshalStackStale is how long a stack entry can go untouched, with no
// approach time still to come, before it is treated as a jet that left (landed
// elsewhere, disconnected, diverted). Entries only ever left on "commencing", so
// each ghost added a slot - and ten minutes in Case III - to every later jet's
// position and approach time ("40 min push time when it should be 10").
const MarshalStackStale = 30 * time.Minute

// pruneStaleLocked drops entries untouched for MarshalStackStale whose approach
// time (if any) is more than five minutes past. Caller holds s.mu.
func (s *MarshalStack) pruneStaleLocked(now time.Time) {
	for cs, ac := range s.aircraft {
		if now.Sub(ac.UpdatedAt) < MarshalStackStale {
			continue
		}
		if !ac.EAT.IsZero() && now.Sub(ac.EAT) < 5*time.Minute {
			continue
		}
		delete(s.aircraft, cs)
	}
}

// Enqueue adds or updates an aircraft in the stack and returns their position and angels.
func (s *MarshalStack) Enqueue(callsign string, fuelState float64) (position, angels int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneStaleLocked(time.Now())
	if ac, ok := s.aircraft[callsign]; ok {
		// Already in stack — just update fuel
		ac.FuelState = fuelState
		ac.UpdatedAt = time.Now()
		return ac.Position, ac.Angels
	}
	// Assign next position
	position = len(s.aircraft) + 1
	angels = StackAngels(position)
	s.aircraft[callsign] = &MarshalAircraft{
		Callsign:  callsign,
		Position:  position,
		Angels:    angels,
		FuelState: fuelState,
		Phase:     "inbound",
		UpdatedAt: time.Now(),
	}
	return position, angels
}

// SetPhase updates an aircraft phase in the stack.
func (s *MarshalStack) SetPhase(callsign, phase string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ac, ok := s.aircraft[callsign]; ok {
		ac.Phase = phase
		ac.UpdatedAt = time.Now()
	}
}

// Remove deletes an aircraft from the stack. Position resequencing and stack
// collapse (step-downs into the freed slot) happen separately via CollapseStack
// so the caller can announce the new altitudes on the radio.
func (s *MarshalStack) Remove(callsign string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.aircraft, callsign)
}

// ReservedAngels returns the currently-assigned stack altitudes for all aircraft,
// excluding excludeCallsign (typically the caller's own slot when re-checking).
// Slots with Angels == 0 (not yet assigned) are skipped.
func (s *MarshalStack) ReservedAngels(excludeCallsign string) []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]int, 0, len(s.aircraft))
	for cs, ac := range s.aircraft {
		if cs == excludeCallsign {
			continue
		}
		if ac.Angels > 0 {
			out = append(out, ac.Angels)
		}
	}
	return out
}

// StepDown describes a stack altitude reassignment produced by CollapseStack.
type StepDown struct {
	Callsign  string
	OldAngels int
	NewAngels int
}

// CollapseStack packs remaining aircraft into consecutive altitudes starting at
// minAngels, ordered by their current Angels ascending so relative order is
// preserved. Returns the list of aircraft whose assigned altitude changed —
// caller is expected to transmit a step-down clearance for each.
//
// Aircraft with Angels == 0 (not yet assigned) are ignored. Position numbers
// are also resequenced 1..N to match the new ordering.
func (s *MarshalStack) CollapseStack(minAngels int) []StepDown {
	s.mu.Lock()
	defer s.mu.Unlock()
	sorted := make([]*MarshalAircraft, 0, len(s.aircraft))
	for _, ac := range s.aircraft {
		if ac.Angels <= 0 {
			continue
		}
		sorted = append(sorted, ac)
	}
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Angels < sorted[j].Angels
	})
	var changes []StepDown
	target := minAngels
	for i, ac := range sorted {
		ac.Position = i + 1
		if ac.Angels != target {
			changes = append(changes, StepDown{
				Callsign:  ac.Callsign,
				OldAngels: ac.Angels,
				NewAngels: target,
			})
			ac.Angels = target
		}
		target++
	}
	return changes
}

// SetWingmen records the section the lead checked in with.
func (s *MarshalStack) SetWingmen(callsign string, wingmen []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ac, ok := s.aircraft[callsign]; ok {
		ac.Wingmen = append([]string(nil), wingmen...)
	}
}

// SetAngels updates the assigned angels for an aircraft already in the stack.
func (s *MarshalStack) SetAngels(callsign string, angels int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ac, ok := s.aircraft[callsign]; ok {
		ac.Angels = angels
	}
}

// SetAssignedRadial stores the Case 3 holding radial for an aircraft.
func (s *MarshalStack) SetAssignedRadial(callsign string, radial int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ac, ok := s.aircraft[callsign]; ok {
		ac.AssignedRadial = radial
	}
}

// SetEAT stores the expected approach time for an aircraft.
func (s *MarshalStack) SetEAT(callsign string, eat time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ac, ok := s.aircraft[callsign]; ok {
		ac.EAT = eat
	}
}

// GetAircraft returns a copy of an aircraft state.
func (s *MarshalStack) GetAircraft(callsign string) (*MarshalAircraft, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ac, ok := s.aircraft[callsign]
	if !ok {
		return nil, false
	}
	copy := *ac
	copy.Wingmen = append([]string(nil), ac.Wingmen...)
	return &copy, true
}

// Count returns the number of aircraft in the stack.
func (s *MarshalStack) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.aircraft)
}

// AirfieldStateSnapshot is a read-only copy of key airfield state for external use.

// GetWindFrom returns wind direction degrees magnetic.
func (s *AirfieldState) GetWindFrom() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.WindFromMag
}

// GetWindKts returns wind speed knots.
func (s *AirfieldState) GetWindKts() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.WindKts
}

// GetWeatherState returns ceiling and altimeter for external use.
func (s *AirfieldState) GetWeatherState() (ceilingFt float64, altimeterInHg float64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.CeilingFt, s.AltimeterInHg
}

// GetVisibilityNm returns current visibility in nautical miles.
func (s *AirfieldState) GetVisibilityNm() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.VisibilityNm
}

// SetActiveRunway directly sets the active runway from ATIS data.
func (s *AirfieldState) SetActiveRunway(designator string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Validate against known runways
	for _, pair := range s.Airfield.RunwayPairs {
		if pair.Primary.Designator == designator || pair.Reciprocal.Designator == designator {
			s.ActiveRunway = designator
			return
		}
	}
	// If not found in pairs, set anyway — ATIS is authoritative
	s.ActiveRunway = designator
}

// UpdateFlightConditions updates ceiling, visibility and night flag,
// then recalculates the FlightMode and RecoveryCase.
func (s *AirfieldState) UpdateFlightConditions(ceilingFt, visNm float64, isNight bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.CeilingFt = ceilingFt
	s.VisibilityNm = visNm
	s.IsNight = isNight
	switch {
	case ceilingFt < 1500 || visNm < 3:
		s.FlightMode = ModeIFR
	default:
		s.FlightMode = ModeVFR
	}
	s.RecoveryCase = s.effectiveRecoveryCase()
}

// RefreshRecoveryCase recomputes RecoveryCase using the supplied night flag
// against the current ceiling/visibility. Returns the previous and new values
// so callers can detect a transition without holding the lock. Used by the
// Marshal loop's periodic tick so night-only transitions (mission time
// crossing dawn/dusk) flip Case without needing a fresh weather update.
func (s *AirfieldState) RefreshRecoveryCase(isNight bool) (old, current RecoveryCase) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.IsNight = isNight
	old = s.RecoveryCase
	s.RecoveryCase = s.effectiveRecoveryCase()
	return old, s.RecoveryCase
}

// effectiveRecoveryCase is the pinned case when one is set, else the case the
// weather and night flag call for. Caller holds s.mu.
func (s *AirfieldState) effectiveRecoveryCase() RecoveryCase {
	if s.CaseOverride != 0 {
		return s.CaseOverride
	}
	return ComputeRecoveryCase(s.CeilingFt, s.VisibilityNm, s.IsNight)
}

// SetRecoveryCaseOverride pins RecoveryCase to c whatever the weather, or
// hands it back to the ceiling/visibility/night computation when c is 0. The
// pin survives weather updates and the periodic refresh, but not a restart.
func (s *AirfieldState) SetRecoveryCaseOverride(c RecoveryCase) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.CaseOverride = c
	s.RecoveryCase = s.effectiveRecoveryCase()
}

// GetRecoveryCaseOverride returns the pinned recovery case, or 0 for auto.
func (s *AirfieldState) GetRecoveryCaseOverride() RecoveryCase {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.CaseOverride
}

// GetFlightMode returns the current flight mode.
func (s *AirfieldState) GetFlightMode() FlightMode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.FlightMode
}

// GetRecoveryCase returns the current carrier recovery case.
func (s *AirfieldState) GetRecoveryCase() RecoveryCase {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.RecoveryCase
}

// GetIsNight returns the current night flag under read lock.
func (s *AirfieldState) GetIsNight() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.IsNight
}

// AllAircraftWithinNm returns ALL tracked aircraft (any phase) within distNm.
// Used for proximity-based proactive triggers like speed checks.
func (s *AirfieldState) AllAircraftWithinNm(distNm float64) []InboundResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	center := s.Airfield.Center
	var results []InboundResult
	for _, ac := range s.tracked {
		if !ac.HasPosition() {
			continue
		}
		d := distanceNm(ac.LastPosition, center)
		if d <= distNm {
			copy := *ac
			results = append(results, InboundResult{Aircraft: &copy, DistanceNm: d})
		}
	}
	return results
}

// InboundsWithinNm returns all inbound-phase aircraft with a fresh telemetry
// position within nm nautical miles of the airfield, sorted closest-first.
func (s *AirfieldState) InboundsWithinNm(nm float64) []InboundResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	center := s.Airfield.Center
	var results []InboundResult
	for _, ac := range s.tracked {
		if !isInboundPhase(ac.Phase) || !ac.HasPosition() {
			continue
		}
		d := distanceNm(ac.LastPosition, center)
		if d <= nm {
			results = append(results, InboundResult{Aircraft: ac, DistanceNm: d})
		}
	}
	// Sort closest first
	for i := 1; i < len(results); i++ {
		for j := i; j > 0 && results[j].DistanceNm < results[j-1].DistanceNm; j-- {
			results[j], results[j-1] = results[j-1], results[j]
		}
	}
	return results
}

// ClosestInboundNm returns the distance in nm of the closest inbound aircraft,
// or -1 if no inbounds have a valid position.
func (s *AirfieldState) ClosestInboundNm() float64 {
	inbounds := s.InboundsWithinNm(200)
	if len(inbounds) == 0 {
		return -1
	}
	return inbounds[0].DistanceNm
}

// ActiveDepartures returns all aircraft currently cleared for takeoff or rolling.
func (s *AirfieldState) ActiveDepartures() []*AircraftState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*AircraftState
	for _, ac := range s.tracked {
		if ac.Phase == PhaseClearedTakeoff {
			out = append(out, ac)
		}
	}
	return out
}

// GetOrCreate returns the AircraftState for callsign, creating it if new.
func (s *AirfieldState) GetOrCreate(callsign string) *AircraftState {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.tracked[callsign]
	if !ok {
		a = &AircraftState{Callsign: callsign, Phase: PhaseUnknown}
		s.tracked[callsign] = a
	}
	return a
}

// Get returns the AircraftState for callsign, or nil if not tracked.
func (s *AirfieldState) Get(callsign string) *AircraftState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tracked[callsign]
}

// AirfieldStateSnapshot is a JSON-friendly copy of key airfield state.
type AirfieldStateSnapshot struct {
	FreqMHz       float64
	ActiveRunway  string
	FlightMode    FlightMode
	RecoveryCase  RecoveryCase
	WindFromMag   float64
	WindKts       float64
	AltimeterInHg float64
	CeilingFt     float64
	VisibilityNm  float64
	IsNight       bool
}

// GetAirfieldStateSnapshot returns a safe copy of airfield state for the dashboard.
func (s *AirfieldState) GetAirfieldStateSnapshot() AirfieldStateSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return AirfieldStateSnapshot{
		ActiveRunway:  s.ActiveRunway,
		FlightMode:    s.FlightMode,
		RecoveryCase:  s.RecoveryCase,
		WindFromMag:   s.WindFromMag,
		WindKts:       s.WindKts,
		AltimeterInHg: s.AltimeterInHg,
		CeilingFt:     s.CeilingFt,
		VisibilityNm:  s.VisibilityNm,
		IsNight:       s.IsNight,
	}
}

// GetAll returns all aircraft in the marshal stack.
func (s *MarshalStack) GetAll() []*MarshalAircraft {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*MarshalAircraft, 0, len(s.aircraft))
	for _, ac := range s.aircraft {
		copy := *ac
		copy.Wingmen = append([]string(nil), ac.Wingmen...)
		result = append(result, &copy)
	}
	return result
}

// GetCat returns the CatState for a given cat number.
func (d *DeckbossState) GetCat(num int) CatState {
	d.mu.Lock()
	defer d.mu.Unlock()
	if num >= 1 && num <= 4 {
		return *d.Cats[num-1]
	}
	return CatState{}
}

// GetCongaLine returns a copy of the conga line.
func (d *DeckbossState) GetCongaLine() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	result := make([]string, len(d.CongaLine))
	copy(result, d.CongaLine)
	return result
}

// GetLandingQueueSnapshot returns a safe copy of the landing queue.
func (s *AirfieldState) GetLandingQueueSnapshot() []*AircraftState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*AircraftState, len(s.LandingQueue))
	for i, ac := range s.LandingQueue {
		copy := *ac
		result[i] = &copy
	}
	return result
}

// GetDepartureQueueSnapshot returns a safe copy of the departure queue
// (head of slice = next to depart, slot 1).
func (s *AirfieldState) GetDepartureQueueSnapshot() []*AircraftState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*AircraftState, len(s.DepartureQueue))
	for i, ac := range s.DepartureQueue {
		copy := *ac
		result[i] = &copy
	}
	return result
}

// LandingQueueLen returns the number of aircraft in the landing queue.
func (s *AirfieldState) LandingQueueLen() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.LandingQueue)
}

// EnqueueLanding adds an aircraft to the landing queue and returns its sequence number.
func (s *AirfieldState) EnqueueLanding(ac *AircraftState) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.LandingQueue {
		if q.Callsign == ac.Callsign {
			return q.SequenceNumber
		}
	}
	s.LandingQueue = append(s.LandingQueue, ac)
	ac.SequenceNumber = len(s.LandingQueue)
	ac.Phase = PhaseSequenced
	ac.Runway = s.ActiveRunway
	// New approach — the wheels-down check is owed again.
	ac.WheelsChecked = false
	return ac.SequenceNumber
}

// EnqueueDeparture adds an aircraft to the departure queue.
func (s *AirfieldState) EnqueueDeparture(ac *AircraftState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.DepartureQueue {
		if q.Callsign == ac.Callsign {
			return
		}
	}
	s.DepartureQueue = append(s.DepartureQueue, ac)
	ac.Phase = PhaseDeparting
	ac.Runway = s.ActiveRunway
	if ac.HoldingShort {
		s.frontOfTaxiers(ac)
	}
}

// MarkHoldingShort flags ac as at the runway. The queue fills in the order jets
// asked for taxi; from here on the order is who reached the runway first
// (Ramstein 2027-01-01: Raider 303 was cleared over 302, who had been holding
// short longer, because 303 had asked for taxi first).
func (s *AirfieldState) MarkHoldingShort(ac *AircraftState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ac.HoldingShort {
		return // keeps its place
	}
	ac.HoldingShort = true
	s.frontOfTaxiers(ac)
}

// frontOfTaxiers moves ac behind the jets already holding short and ahead of
// those still taxiing. Caller holds s.mu.
func (s *AirfieldState) frontOfTaxiers(ac *AircraftState) {
	at := -1
	for i, q := range s.DepartureQueue {
		if q == ac {
			at = i
			break
		}
	}
	if at < 0 {
		return
	}
	rest := append(append([]*AircraftState{}, s.DepartureQueue[:at]...), s.DepartureQueue[at+1:]...)
	to := 0
	for i, q := range rest {
		if q.HoldingShort {
			to = i + 1
		}
	}
	s.DepartureQueue = append(append(append([]*AircraftState{}, rest[:to]...), ac), rest[to:]...)
}

// NextToLand returns the aircraft next in the landing sequence, or nil if empty.
func (s *AirfieldState) NextToLand() *AircraftState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.LandingQueue) == 0 {
		return nil
	}
	return s.LandingQueue[0]
}

// ClearToLand moves an aircraft to ClearedLand and rebuilds sequence numbers.
func (s *AirfieldState) ClearToLand(callsign string) *AircraftState {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, ac := range s.LandingQueue {
		if ac.Callsign == callsign {
			ac.Phase = PhaseClearedLand
			s.LandingQueue = append(s.LandingQueue[:i], s.LandingQueue[i+1:]...)
			for j, q := range s.LandingQueue {
				q.SequenceNumber = j + 1
			}
			return ac
		}
	}
	return nil
}

// ClearForTakeoff marks aircraft as takeoff cleared. Returns true if successful.
func (s *AirfieldState) ClearForTakeoff(callsign string) *AircraftState {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, ac := range s.DepartureQueue {
		if ac.Callsign == callsign {
			ac.Phase = PhaseClearedTakeoff
			s.DepartureQueue = append(s.DepartureQueue[:i], s.DepartureQueue[i+1:]...)
			s.LastDepartureClearedAt = time.Now()
			if s.DepartureExtra != nil {
				s.LastDepartureClearedAt = s.LastDepartureClearedAt.Add(s.DepartureExtra(callsign))
			}
			return ac
		}
	}
	return nil
}

// DeparturePosition returns the 1-based position of callsign in the
// DepartureQueue, or 0 if not present. Used by the queue-position suffix
// to tell pilots where they are in line.
func (s *AirfieldState) DeparturePosition(callsign string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i, ac := range s.DepartureQueue {
		if ac.Callsign == callsign {
			return i + 1
		}
	}
	return 0
}

// DepartureAheadOf returns the callsign immediately ahead of the given
// callsign in the DepartureQueue, or "" if the given aircraft is first
// or not in queue.
func (s *AirfieldState) DepartureAheadOf(callsign string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i, ac := range s.DepartureQueue {
		if ac.Callsign == callsign && i > 0 {
			return s.DepartureQueue[i-1].Callsign
		}
	}
	return ""
}

// TimeSinceLastDeparture returns the time elapsed since the most recent
// successful ClearForTakeoff. Returns a very large duration (effectively
// "infinite") if no departure has ever been cleared, so the spacing gate
// always permits the first one through.
func (s *AirfieldState) TimeSinceLastDeparture() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.LastDepartureClearedAt.IsZero() {
		return 24 * time.Hour
	}
	return time.Since(s.LastDepartureClearedAt)
}

// Remove drops an aircraft from all tracking.
func (s *AirfieldState) Remove(callsign string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tracked, callsign)
	s.LandingQueue = filterQueue(s.LandingQueue, callsign)
	s.DepartureQueue = filterQueue(s.DepartureQueue, callsign)
	for i, q := range s.LandingQueue {
		q.SequenceNumber = i + 1
	}
}

// PruneStale removes aircraft that haven't transmitted in > threshold.
func (s *AirfieldState) PruneStale(threshold time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for cs, ac := range s.tracked {
		if !ac.LastContact.IsZero() && now.Sub(ac.LastContact) > threshold {
			delete(s.tracked, cs)
			s.LandingQueue = filterQueue(s.LandingQueue, cs)
			s.DepartureQueue = filterQueue(s.DepartureQueue, cs)
		}
	}
	for i, q := range s.LandingQueue {
		q.SequenceNumber = i + 1
	}
}
// SetHoldingShort marks the first queued departure as holding short.
func (s *AirfieldState) SetHoldingShort(callsign string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ac := range s.DepartureQueue {
		if ac.Callsign == callsign {
			ac.HoldingShort = true
			ac.Phase = PhaseHoldingShort
			return
		}
	}
}

// NextDeparture returns the first aircraft in the departure queue, or nil if empty.
func (s *AirfieldState) NextDeparture() *AircraftState {
	if len(s.DepartureQueue) == 0 {
		return nil
	}
	return s.DepartureQueue[0]
}

// DepartureQueueLen returns the current departure queue length.
func (s *AirfieldState) DepartureQueueLen() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.DepartureQueue)
}

func filterQueue(q []*AircraftState, callsign string) []*AircraftState {
	out := q[:0]
	for _, ac := range q {
		if ac.Callsign != callsign {
			out = append(out, ac)
		}
	}
	return out
}

// Rename moves the aircraft tracked as from to the callsign to, keeping its
// place in both queues. Used when one radio called in under two callsigns
// (Whisper heard "Veta 201" for "Venom 201", Senaki 2026-10-15): one jet, so
// one entry. If to is already tracked, from is dropped instead. Returns false
// when from is not tracked.
func (s *AirfieldState) Rename(from, to string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ac, ok := s.tracked[from]
	if !ok || from == to {
		return false
	}
	delete(s.tracked, from)
	if _, exists := s.tracked[to]; exists {
		s.LandingQueue = filterQueue(s.LandingQueue, from)
		s.DepartureQueue = filterQueue(s.DepartureQueue, from)
		for i, q := range s.LandingQueue {
			q.SequenceNumber = i + 1
		}
		return true
	}
	ac.Callsign = to
	s.tracked[to] = ac
	return true
}

// NextReadyDeparture is the first queued departure that has called holding
// short and is not yet cleared: the one the tower releases next. A jet still
// taxiing does not hold up one that is waiting at the runway - the queue
// head that blocked Venom 201 at Senaki (2026-10-15 18:36) had only been
// cleared to taxi. A jet already told to line up and wait goes first: it is on
// the runway, whatever order the queue was built in.
func (s *AirfieldState) NextReadyDeparture() *AircraftState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ac := range s.DepartureQueue {
		if ac.HoldingShort && !ac.TakeoffCleared && !ac.AutoReleaseAt.IsZero() {
			return ac
		}
	}
	for _, ac := range s.DepartureQueue {
		if ac.HoldingShort && !ac.TakeoffCleared {
			return ac
		}
	}
	return nil
}

// LinedUpDeparture returns a queued departure other than callsign that was told
// to line up and wait and is still inside its auto-release gap, or nil.
func (s *AirfieldState) LinedUpDeparture(callsign string, now time.Time) *AircraftState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ac := range s.DepartureQueue {
		if ac.Callsign != callsign && ac.HoldingShort && !ac.TakeoffCleared && now.Before(ac.AutoReleaseAt) {
			return ac
		}
	}
	return nil
}

// TrackedCallsigns lists every callsign the tower is tracking.
func (s *AirfieldState) TrackedCallsigns() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.tracked))
	for cs := range s.tracked {
		out = append(out, cs)
	}
	return out
}
