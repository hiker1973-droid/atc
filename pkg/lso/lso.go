// Package lso is SkyEye's Paddles: it watches jets fly the groove to the
// carrier from Tacview positions and decides what the LSO says. It is pure
// (no sockets, no audio) so the geometry and the calls can be tested with
// synthetic tracks; cmd/atc/lso.go feeds it Tacview and speaks its calls.
//
// Operator 2026-10-17: own role on 128.300 (Hornet COMM2 CH4), OpenAI voice,
// live calls from the first build. Tacview gives position, pitch and heading
// at ~4.7 Hz and no AoA, so on-speed is estimated from pitch minus the flight
// path angle and only called when it is well off.
package lso

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Deck geometry for a Nimitz-class carrier in DCS, measured from the ship's
// Tacview reference point along its centreline (MOOSE AIRBOSS's Nimitz values).
// LandingLateralM and the touchdown point are first guesses: every trap is
// logged with where it touched down so they can be calibrated.
type Params struct {
	DeckHeightM     float64 // deck above the ship reference point
	SternM          float64 // stern, metres along the centreline (negative = aft)
	WiresFromSternM [4]float64
	AngledDeckDeg   float64 // landing-area axis relative to the ship's heading
	LandingLateralM float64 // landing point offset from the centreline, starboard positive
	GlideslopeDeg   float64
	HookBelowRefM   float64 // jet's Tacview reference point above its hook; the glideslope is flown by the hook
	// HookAftOfRefM is the hook behind the jet's reference point. Without it
	// Raider 302's 13:57 trap on 2026-10-17 was estimated a 2 wire, touching
	// 6 m short of the aim point; DCS's LSO (Tactical Paddles) gave it the 1
	// wire. A Hornet's hook is ~7 m behind its centre.
	HookAftOfRefM float64
	// TouchdownCalM moves the estimated touchdown aft. Against DCS's wire
	// for five traps on 2026-10-17 (11:00 W2, 11:11 W4, 13:06 W3, 13:46 W1,
	// 13:57 W1) every value from 10 to 13 m gets all five right.
	TouchdownCalM float64
	// HookTouchFromSternM is where the lens puts the hook: 230 ft from the
	// stern for the 3 wire, crossing the ramp at 14.1 ft (DCS Supercarrier
	// guide, LSO station). 3.5 deg over 70 m is that 14.1 ft.
	HookTouchFromSternM float64
}

// NimitzParams are the defaults for CVN-72 Abe.
func NimitzParams() Params {
	return Params{
		DeckHeightM:     20.1,
		SternM:          -164,
		WiresFromSternM: [4]float64{55, 67, 79, 92},
		AngledDeckDeg:   -9.14,
		LandingLateralM: -4, // 5 passes in the 2026-10-17 Day recording touched 0-8 m port
		GlideslopeDeg:   3.5,
		HookBelowRefM:   2.5,
		HookAftOfRefM:   7,
		TouchdownCalM:   20,

		HookTouchFromSternM: 70.1,
	}
}

// landingFromRefM is the target hook touchdown point (for the 3 wire), metres
// along the ship's centreline from its reference point.
func (p Params) landingFromRefM() float64 { return p.SternM + p.HookTouchFromSternM }

// InLandingArea reports whether an aircraft is on the landing area (stern to
// past the 4 wire's run-out, on the angled deck): a foul deck for the next jet.
func (p Params) InLandingArea(s Ship, smp Sample) bool {
	g := p.toGroove(s, smp)
	fwd := -g.astern
	return fwd > -p.HookTouchFromSternM && fwd < 190 && math.Abs(g.right) < 18 && g.height < 8
}

// Ship is the carrier at one instant.
type Ship struct {
	Lat, Lon   float64
	HeadingDeg float64 // true, direction of travel
	SpeedMps   float64
}

// Sample is one Tacview position of a jet.
type Sample struct {
	At       time.Time
	Lat, Lon float64
	AltM     float64 // MSL
	PitchDeg float64
	HasPitch bool
}

// groovePos is a jet in the landing area's frame.
type groovePos struct {
	astern float64 // metres behind the landing point along the landing axis (negative = past it)
	right  float64 // metres right of the landing axis
	height float64 // metres above the deck
}

const (
	mPerDegLat = 110540.0
	mPerNm     = 1852.0
	mpsPerKt   = 0.514444
)

// local returns (east, north) metres of (lat, lon) from the ship.
func local(s Ship, lat, lon float64) (float64, float64) {
	return (lon - s.Lon) * 111320.0 * math.Cos(s.Lat*math.Pi/180), (lat - s.Lat) * mPerDegLat
}

func unit(deg float64) (float64, float64) {
	r := deg * math.Pi / 180
	return math.Sin(r), math.Cos(r) // east, north
}

// landingPoint is where a jet's Tacview reference point is when its hook is
// on the aim point (east, north metres from the ship): along the ship's
// centreline from its reference point, sideways, then the hook's distance
// back up the landing axis.
func (p Params) landingPoint(s Ship) (float64, float64) {
	se, sn := unit(s.HeadingDeg)
	re, rn := unit(s.HeadingDeg + 90)
	ae, an := unit(s.HeadingDeg + p.AngledDeckDeg)
	return se*p.landingFromRefM() + re*p.LandingLateralM + ae*p.HookAftOfRefM,
		sn*p.landingFromRefM() + rn*p.LandingLateralM + an*p.HookAftOfRefM
}

// toGroove puts a sample in the landing frame (the hook's position).
func (p Params) toGroove(s Ship, smp Sample) groovePos {
	e, n := local(s, smp.Lat, smp.Lon)
	le, ln := p.landingPoint(s)
	de, dn := e-le, n-ln
	ae, an := unit(s.HeadingDeg + p.AngledDeckDeg)
	be, bn := unit(s.HeadingDeg + p.AngledDeckDeg + 90)
	return groovePos{
		astern: -(de*ae + dn*an),
		right:  de*be + dn*bn,
		height: smp.AltM - p.DeckHeightM - p.HookBelowRefM,
	}
}

// Deviations of a groove position in degrees: glideslope (+ high) and lineup
// (+ right of centreline).
func (p Params) deviations(g groovePos) (gs, lineup float64) {
	x := math.Max(g.astern, 1)
	return math.Atan2(g.height, x)*180/math.Pi - p.GlideslopeDeg, math.Atan2(g.right, x) * 180 / math.Pi
}

// Call is something Paddles says.
type Call string

// The lines follow the DCS Supercarrier LSO (Supercarrier Operations Guide,
// Case I "Inside 3/4 mile"), checked 2026-10-17.
const (
	CallRogerBall    Call = "Roger ball."
	CallClara        Call = "Paddles contact, keep it coming."
	CallCallTheBall  Call = "Hornet in the groove, three-quarters of a mile, call the ball." // operator 2026-11-21 (said at 0.9 nm since 2026-11-27)
	CallHigh         Call = "You're high."
	CallHighBring    Call = "You're high, bring it down." // high for more than 3 s
	CallLittleHigh   Call = "A little high."
	CallLittleLow    Call = "A little low."        // 0.35-0.6 deg low: graded (LO), too small for power
	CallLowPower     Call = "You're low, power."   // far out
	CallPower        Call = "Power!"               // in close; stern (operator 2026-10-17, take B)
	CallPowerUrgent  Call = "POWER!"               // still low 2 s after a power call
	CallPowerSink    Call = "Power, power, POWER!" // far below and sinking
	CallEasy         Call = "Easy with it."        // over-correcting after a power call
	CallRight        Call = "Right for lineup."
	CallLeft         Call = "Come left."
	CallLinedUpLeft  Call = "You're lined up left." // far left, farther out
	CallLinedUpRight Call = "You're lined up right."
	CallFast         Call = "You're fast."
	CallSlow         Call = "You're slow."
	CallWaveOff      Call = "Wave off, wave off, wave off."
	CallBolter       Call = "Bolter, bolter, bolter."
)

// FoulDeckCall is the foul-deck wave-off, by modex, sending him round to land
// again (operator 2026-10-18: "XXX fouled deck wave off wave off proceed to
// bolter"). "Raider 312" is "312": short, with seconds to the deck. A callsign
// without a modex is said whole.
func FoulDeckCall(callsign string) Call {
	who := callsign
	if i := strings.LastIndexByte(callsign, ' '); i >= 0 {
		if m := callsign[i+1:]; m != "" && strings.Trim(m, "0123456789") == "" {
			who = m
		}
	}
	return Call(who + foulDeckTail)
}

const foulDeckTail = ", foul deck, wave off, wave off, proceed to bolter pattern."

// AllCalls lists every fixed line, so the role can render them at start-up
// and speak them without waiting for TTS.
var AllCalls = []Call{CallRogerBall, CallClara, CallCallTheBall, CallHigh, CallHighBring, CallLittleHigh,
	CallLittleLow, CallLowPower, CallPower, CallPowerUrgent, CallPowerSink, CallEasy, CallRight, CallLeft, CallLinedUpLeft,
	CallLinedUpRight, CallFast, CallSlow, CallWaveOff, CallBolter}

// IsWaveOff reports a wave-off call (either form).
func IsWaveOff(c Call) bool {
	return c == CallWaveOff || strings.HasSuffix(string(c), foulDeckTail)
}

// Thresholds. Distances are metres astern of the landing point.
const (
	grooveStartM    = 2400.0 // ~1.3 nm: a pass starts inside this
	grooveMinM      = 120.0  // in the gate at least this far out
	grooveMaxHeight = 450.0  // and below ~1,500 ft
	grooveMaxLineup = 12.0   // and within this many degrees of centreline
	grooveMaxHdgOff = 35.0   // and pointing roughly down the landing axis
	grooveMaxGS     = 2.5    // and no more than this many degrees above the glideslope
	grooveMaxLow    = 3.4    // or below it (3.5 below is on the water)
	closeInM        = 300.0  // inside this, lineup is judged in metres
	waveOffRightM   = 10.0   // off the landing axis this far in close
	waveOffLowM     = 3.0    // or this far below the glideslope (the hook clears the ramp by ~4.3 m)
	callsFromM      = 1500.0 // deviation calls from ~0.8 nm (earlier after a ball call)
	callsUntilM     = 70.0   // nothing but wave off over the ramp
	// callTheBallM: 1.0 nm (operator 2026-11-27; was 3/4 nm, briefly 0.9). At ~111 kt
	// closure the prompt, his ball call and "roger ball" take ~7.5 s, so the ball
	// call lands ~0.8 nm. Roger ball, then the calls guide him in.
	callTheBallM = 1852.0
	ballWaitFor  = 8 * time.Second // corrections held this long after the prompt for his ball call
	foulDeckM    = 463.0           // 1/4 nm: a foul deck here is a wave-off (operator 2026-10-18)
	redDeckFor   = 3 * time.Minute // a "red deck" with no "green deck" lapses after this
	gapMin       = 2 * time.Second
	sameCallGap  = 8 * time.Second // "a little high" every 4.5 s was nagging
	// ballCallGap: once he has called the ball, a call every second while he
	// is off (operator 2026-10-18: "update my track after call the ball once
	// a second until landing"; three "right for lineup" 8 s apart were slow).
	ballCallGap = time.Second
	lostAfter   = 6 * time.Second
	onDeckM     = 1.0 // hook height above the deck
	// deckLevelM is where a jet on deck sits in the track's hook height: the
	// five 2026-10-17 traps all settled at -0.5 to -0.65 m.
	deckLevelM = -0.55
	// trapRunoutM: a trapped jet stops this far past the wire that caught it.
	// Seven traps with DCS's wire (2026-10-17/18) stopped 90-121 m past the
	// aim point, 1 wire to 4 wire; 101.4 - 105.6 m fits all seven. The touch
	// point does not: a hook that skips wires (302's 14:56 cut touched just
	// past the ramp and caught the 3) fooled it.
	trapRunoutM = 103.5
	// rampLowM / rampCutM: the hook's height at the ramp against Paddles'
	// glide path. DCS called "LOAR" at -0.4 m (312, 10:28) and cut the pass
	// at -2.8 m (302, 14:56); five passes +0.65 to +1.3 m had no LOAR.
	rampLowM      = 0.0
	rampCutM      = -1.8
	trapRelKts    = 20.0
	bolterRelKts  = 60.0
	bolterPastM   = 115.0 // past the 4 wire, beyond a trap's run-out (4-wire traps stopped ~100 m past it)
	hornetOnSpeed = 8.1
)

// Pass is one jet's approach, from entering the groove to trap, bolter or
// leaving.
type Pass struct {
	Callsign string
	Model    string
	Started  time.Time

	samples   []passSample
	ballAt    time.Time
	clara     bool
	askedBall bool
	lastCall  time.Time
	lastSaid  map[Call]time.Time
	calls     []string
	waveOff   bool

	waveOffRepeated bool
	foulDeck        bool
	redDeck         bool // the foul deck was a "red deck" with no "green deck" yet
	highSince       time.Time

	touchdown   *passSample
	bolterSaid  bool
	outcome     string // "trap", "bolter", "wave off", "no touch", "left"
	minAstern   float64
	trapStopFwd float64
	// rampLow is the hook's height against the glide path as it crossed the
	// ramp (metres, - = low); hasRamp once it has.
	rampLow float64
	hasRamp bool
	rampAt  time.Time
}

type passSample struct {
	at          time.Time
	g           groovePos
	gs, lineup  float64
	aoa         float64
	hasAoA      bool
	relSpeedKts float64
}

// Tracker holds the passes in progress.
type Tracker struct {
	P      Params
	passes map[string]*Pass
	prev   map[string]Sample
	// foul is set by the feed when another aircraft is on the landing area.
	foul bool
	// redDeckAt is when the last jet to land called "red deck"; zero once he
	// calls "green deck" (clear of the landing area).
	redDeckAt time.Time
	// OnPass, if set, is called with the callsign when a pass starts, so the
	// role can render his foul-deck call before it is needed.
	OnPass func(callsign string)
	// lastTrap is the last jet to trap, and when: his "green deck" may not
	// carry a callsign.
	lastTrap   string
	lastTrapAt time.Time
	// Done receives each finished pass's summary line.
	Done func(summary string)
	// OnTrack, if set, gets each finished pass's track (see passTrack) for the
	// greenie board's pass cards.
	OnTrack func(callsign, track string)
	// OnPattern, if set, gets the jet's last minutes in the ship's frame (see
	// patternTrack) for the pass card's approach view.
	OnPattern func(callsign, pattern string)
	// Case, if set, is the recovery case now (1, 2 or 3; 0 = not known): the
	// summary says ", case III" so the greenie board can mark night passes.
	Case func() int
	// StraightIn: this jet is on the Case III final whatever the case (a Case II
	// jet that never saw the ship), so no downwind comes before its groove.
	StraightIn func(callsign string) bool
	// shipHeading is the carrier's heading (true) at the last sample: the BRC the
	// pass cards show.
	shipHeading float64
	// shipKts is the carrier's speed (knots) at the last sample: with the wind it gives the wind over the deck.
	shipKts float64
	// hist is every jet's last few minutes relative to the ship, for the
	// Case I pattern (pattern.go).
	hist map[string][]patSample
	// earlyBalls are ball calls heard before any pass was tracking (the jet was still outside the groove, or off Tacview):
	// the pass that starts a moment later is his, and Paddles does not ask him for the ball again (Raider 302, Day 2026-11-22
	// 17:34:54 "Hornet ball" rogered, then "Hornet in the groove, call the ball" at 17:35:18).
	earlyBalls []earlyBall
	// finishedAt is when each jet's last pass ended: a ball call just after it is not for the next pass.
	finishedAt map[string]time.Time
	// lastPassEnd is when each jet's last pass ended, kept for recentPassWindow: a jet that has just flown a pass
	// (bolter, wave-off) is already in the pattern, and its history is wiped at each pass.
	lastPassEnd map[string]time.Time
}

type earlyBall struct {
	modex string
	clara bool
	at    time.Time
}

// earlyBallWindow is how long a ball call heard before the pass starts still counts for it.
const earlyBallWindow = 90 * time.Second

// afterPassBallS is how long after a pass ends a ball call naming that jet is ignored (a late or wingman call).
const afterPassBallS = 20 * time.Second

// recentPassWindow: a jet that finished a pass this recently skips the Case I downwind gate. Its history was wiped at
// the end of that pass, so a short bolter pattern ending in a long straight-in looked like a run up the initial
// (Raider 035, Day 2026-12-10 19:37: DCS wire 2, never tracked).
const recentPassWindow = 10 * time.Minute

// promptMinAstern is how close in "call the ball" is still worth saying: inside this the jet is about to land.
const promptMinAstern = 400.0

func modexOf(callsign string) string { return strings.ReplaceAll(callsign, " ", "") }

// NewTracker returns a Tracker with p.
func NewTracker(p Params) *Tracker {
	return &Tracker{P: p, passes: make(map[string]*Pass), prev: make(map[string]Sample)}
}

// SetDeckFoul tells the tracker whether the landing area is foul.
func (t *Tracker) SetDeckFoul(foul bool) { t.foul = foul }

// SetRedDeck records the landed jet's "red deck" (red true) or "green deck"
// (red false) heard on the net. Until green deck, the next jet is waved off at
// a quarter mile.
func (t *Tracker) SetRedDeck(red bool, now time.Time) {
	if red {
		t.redDeckAt = now
	} else {
		t.redDeckAt = time.Time{}
	}
}

// LastTrap is the callsign of the jet that trapped within the last few
// minutes, or "".
func (t *Tracker) LastTrap(now time.Time) string {
	if t.lastTrap == "" || now.Sub(t.lastTrapAt) > redDeckFor {
		return ""
	}
	return t.lastTrap
}

// RedDeck reports a "red deck" still waiting for its "green deck".
func (t *Tracker) RedDeck(now time.Time) bool {
	return !t.redDeckAt.IsZero() && now.Sub(t.redDeckAt) < redDeckFor
}

// InGroove reports the callsigns with a pass in progress.
func (t *Tracker) InGroove() []string {
	var out []string
	for cs := range t.passes {
		out = append(out, cs)
	}
	sort.Strings(out)
	return out
}

func angleDiff(a, b float64) float64 {
	d := math.Mod(math.Abs(a-b), 360)
	if d > 180 {
		d = 360 - d
	}
	return d
}

func bearingDeg(dE, dN float64) float64 {
	return math.Mod(math.Atan2(dE, dN)*180/math.Pi+360, 360)
}

// Update feeds one jet sample against the ship at that moment and returns what
// Paddles should say now ("" for nothing).
func (t *Tracker) Update(callsign, model string, s Ship, smp Sample) Call {
	prev, havePrev := t.prev[callsign]
	t.prev[callsign] = smp
	g := t.P.toGroove(s, smp)
	gs, lineup := t.P.deviations(g)
	t.shipHeading = s.HeadingDeg
	t.shipKts = s.SpeedMps / mpsPerKt

	ps := passSample{at: smp.At, g: g, gs: gs, lineup: lineup}
	var trackDeg float64
	haveTrack, descending := false, false
	if havePrev {
		dt := smp.At.Sub(prev.At).Seconds()
		if dt > 0.05 && dt < 3 {
			e1, n1 := local(s, prev.Lat, prev.Lon)
			e2, n2 := local(s, smp.Lat, smp.Lon)
			ve, vn := (e2-e1)/dt, (n2-n1)/dt
			se, sn := unit(s.HeadingDeg)
			re, rn := ve-se*s.SpeedMps, vn-sn*s.SpeedMps
			ps.relSpeedKts = math.Hypot(re, rn) / mpsPerKt
			gsMps := math.Hypot(ve, vn)
			if gsMps > 20 {
				trackDeg, haveTrack = bearingDeg(ve, vn), true
				descending = smp.AltM-prev.AltM < -math.Tan(0.5*math.Pi/180)*gsMps*dt
			}
			if smp.HasPitch && gsMps > 20 {
				gamma := math.Atan2((smp.AltM-prev.AltM)/dt, gsMps) * 180 / math.Pi
				ps.aoa, ps.hasAoA = smp.PitchDeg-gamma, true
			}
		}
	}

	t.record(callsign, s, smp, trackDeg, haveTrack)

	pass := t.passes[callsign]
	if pass == nil {
		axis := math.Mod(s.HeadingDeg+t.P.AngledDeckDeg+360, 360)
		// A groove descends near the glideslope; the overhead break and
		// upwind fly-bys (level, several degrees high) are not passes. A jet
		// low and flat is: that is the dangerous one (15:38 Day, GS -2.9).
		high := gs > 0 && (!descending || gs > grooveMaxGS)
		if !haveTrack || high || gs < -grooveMaxLow || g.astern > grooveStartM || g.astern < grooveMinM || g.height > grooveMaxHeight ||
			g.height < 0 || math.Abs(lineup) > grooveMaxLineup || angleDiff(trackDeg, axis) > grooveMaxHdgOff {
			return ""
		}
		// Case I/II: the groove comes after the break and the abeam. A jet
		// descending up the initial passes the gate above (Wilbur, Day
		// 2026-11-29 11:11: groove call and a graded wave-off on his 3 mile
		// initial), so no pass starts until he has flown downwind.
		if t.caseFor(callsign) != 3 {
			if end, ok := t.lastPassEnd[callsign]; !(ok && smp.At.Sub(end) < recentPassWindow) && !t.downwindSinceInitial(callsign) {
				return ""
			}
		}
		pass = &Pass{Callsign: callsign, Model: model, Started: smp.At, lastSaid: make(map[Call]time.Time), minAstern: g.astern}
		t.passes[callsign] = pass
		if e, ok := t.takeEarlyBall(callsign, smp.At); ok {
			pass.ballAt, pass.clara = e.at, e.clara
		}
		if t.OnPass != nil {
			t.OnPass(callsign)
		}
	}
	pass.samples = append(pass.samples, ps)
	if g.astern < pass.minAstern {
		pass.minAstern = g.astern
	}
	call := t.decide(pass, ps)
	if pass.outcome != "" {
		t.finish(pass)
	}
	return call
}

// Expire ends passes that stopped getting samples (jet left Tacview, crashed,
// or the feed dropped).
func (t *Tracker) Expire(now time.Time) {
	keep := t.earlyBalls[:0]
	for _, e := range t.earlyBalls {
		if now.Sub(e.at) <= earlyBallWindow {
			keep = append(keep, e)
		}
	}
	t.earlyBalls = keep
	for cs, at := range t.finishedAt {
		if now.Sub(at) > afterPassBallS {
			delete(t.finishedAt, cs)
		}
	}
	for cs, h := range t.hist {
		if len(h) == 0 || now.Sub(h[len(h)-1].at) > patternKeep {
			delete(t.hist, cs) // gone without a pass
		}
	}
	for _, p := range t.passes {
		if len(p.samples) > 0 && now.Sub(p.samples[len(p.samples)-1].at) > lostAfter {
			if p.outcome == "" {
				p.outcome = "lost"
			}
			t.finish(p)
		}
	}
}

// BallCall records a ball call heard on the net. modex is the digits the pilot
// gave ("302"); clara is "Clara" (no ball in sight). It always returns a reply,
// even with nobody in the groove: the jet may be off Tacview.
func (t *Tracker) BallCall(modex string, clara bool, now time.Time) Call {
	var match *Pass
	for cs, p := range t.passes {
		if modex != "" && strings.Contains(strings.ReplaceAll(cs, " ", ""), modex) {
			match = p
			break
		}
	}
	if match == nil && len(t.passes) == 1 {
		for _, p := range t.passes {
			match = p
		}
	}
	if match != nil {
		match.ballAt, match.clara = now, clara
		match.lastCall = now
		what := "roger ball"
		if clara {
			what = "clara"
		}
		match.calls = append(match.calls, fmt.Sprintf("%s %.1fs", what, now.Sub(match.Started).Seconds()))
	}
	if match == nil && modex != "" && !t.justFinished(modex, now) {
		t.earlyBalls = append(t.earlyBalls, earlyBall{modex, clara, now})
		if len(t.earlyBalls) > 8 {
			t.earlyBalls = t.earlyBalls[len(t.earlyBalls)-8:]
		}
	}
	if clara {
		return CallClara
	}
	return CallRogerBall
}

// justFinished reports whether a jet matching modex ended its pass within afterPassBallS.
func (t *Tracker) justFinished(modex string, now time.Time) bool {
	for cs, at := range t.finishedAt {
		if strings.HasSuffix(modexOf(cs), modex) && now.Sub(at) < afterPassBallS {
			return true
		}
	}
	return false
}

// takeEarlyBall returns the ball call this jet made just before its pass began, if any, and forgets it.
func (t *Tracker) takeEarlyBall(callsign string, now time.Time) (earlyBall, bool) {
	for i := len(t.earlyBalls) - 1; i >= 0; i-- {
		e := t.earlyBalls[i]
		if now.Sub(e.at) > earlyBallWindow {
			continue
		}
		if e.modex != "" && strings.HasSuffix(modexOf(callsign), e.modex) {
			t.earlyBalls = append(t.earlyBalls[:i], t.earlyBalls[i+1:]...)
			return e, true
		}
	}
	return earlyBall{}, false
}

// smoothed is the median glideslope and lineup of the last three samples, so
// one jittery position doesn't trigger a call.
func smoothed(ss []passSample) (gs, lineup float64) {
	n := len(ss)
	if n > 3 {
		ss = ss[n-3:]
	}
	g := make([]float64, len(ss))
	l := make([]float64, len(ss))
	for i, s := range ss {
		g[i], l[i] = s.gs, s.lineup
	}
	sort.Float64s(g)
	sort.Float64s(l)
	return g[len(g)/2], l[len(l)/2]
}

func (t *Tracker) say(p *Pass, c Call, now time.Time) Call {
	if !IsWaveOff(c) && c != CallBolter {
		gap, same := gapMin, sameCallGap
		if !p.ballAt.IsZero() {
			gap, same = ballCallGap, ballCallGap
		}
		if now.Sub(p.lastCall) < gap || now.Sub(p.lastSaid[c]) < same {
			return ""
		}
	}
	p.lastCall, p.lastSaid[c] = now, now
	p.calls = append(p.calls, fmt.Sprintf("%s %.1fs", strings.TrimSuffix(strings.ToLower(string(c)), "."), now.Sub(p.Started).Seconds()))
	return c
}

func (t *Tracker) decide(p *Pass, s passSample) Call {
	g := s.g
	// On deck: the hook down at deck level. Not "within a metre of it": a jet
	// low over the ramp (Raider 302, Day 2026-10-18 14:56, DCS "LOAR" cut, 3
	// wire) is that close long before it lands, and was called a 1 wire. The
	// touch point is where the jet's last descent meets deck level (4.7 Hz is
	// ~15 m a sample).
	if n := len(p.samples); !p.hasRamp && n >= 2 {
		pr, stern := p.samples[n-2].g, t.P.HookTouchFromSternM
		if pr.astern > stern && g.astern <= stern {
			h := pr.height + (g.height-pr.height)*(pr.astern-stern)/(pr.astern-g.astern)
			p.rampLow, p.hasRamp = h-math.Tan(t.P.GlideslopeDeg*math.Pi/180)*stern, true
			p.rampAt = s.at
		}
	}
	if p.touchdown == nil && g.height < deckLevelM+0.3 && g.astern < 60 {
		td := s
		td.g.astern = t.touchdownAstern(p)
		// Calibrated against DCS's wire (Tactical Paddles, 5 traps on
		// 2026-10-17; anything from 17.6 to 22.7 m fits all five).
		td.g.astern += t.P.TouchdownCalM
		p.touchdown = &td
	}
	if p.touchdown != nil {
		fwd := -g.astern
		switch {
		case s.relSpeedKts > 0 && s.relSpeedKts < trapRelKts && g.height < onDeckM:
			p.outcome, p.trapStopFwd = "trap", fwd
		// The 2026-10-17 Day recording: a trap still rolls at touchdown speed
		// 30 m past the 4 wire and stops ~100 m past the aim point; a bolter
		// is still at 120+ kt there.
		case !p.bolterSaid && fwd > t.wireFwd(4)+bolterPastM && s.relSpeedKts > bolterRelKts:
			p.bolterSaid = true
			if !p.waveOff {
				p.outcome = "bolter"
				return t.say(p, CallBolter, s.at)
			}
		case fwd > 350:
			p.outcome = "bolter"
		}
		return ""
	}
	if g.astern < -30 && g.height > 15 {
		if p.waveOff {
			p.outcome = "wave off"
		} else {
			p.outcome = "no touch"
		}
		return ""
	}
	if g.astern > grooveStartM+600 || g.height > grooveMaxHeight+150 ||
		(g.astern > closeInM && math.Abs(s.lineup) > grooveMaxLineup+8) {
		if p.waveOff {
			p.outcome = "wave off"
		} else {
			p.outcome = "left"
		}
		return ""
	}
	if p.waveOff {
		// Repeat once if he is still coming in close.
		// The foul-deck call already says it twice.
		c := CallWaveOff
		if !p.foulDeck && !p.waveOffRepeated && g.astern > 0 && g.astern < 500 && s.at.Sub(p.lastSaid[c]) > 3*time.Second {
			p.waveOffRepeated = true
			return t.say(p, c, s.at)
		}
		return ""
	}
	if len(p.samples) < 3 {
		return ""
	}
	gs, lineup := smoothed(p.samples)
	rate := gsRate(p.samples)

	// Foul deck at a quarter mile: another aircraft on the landing area
	// (Tacview), or the last jet down called "red deck" and not yet "green deck".
	if g.astern < foulDeckM {
		if red := t.RedDeck(s.at); t.foul || red {
			p.waveOff, p.foulDeck, p.redDeck = true, true, red
			return t.say(p, FoulDeckCall(p.Callsign), s.at)
		}
	}
	// Wave off: dangerously low or badly lined up in close. Degrees grow as
	// range closes, so in close it is metres; past the ramp he is landing
	// (the 2026-10-17 recordings had three good passes waved off 35-50 m
	// short of the aim point, a metre low).
	var waveOff bool
	switch {
	case g.astern <= t.P.HookTouchFromSternM:
	case g.astern < closeInM:
		low := g.height - math.Tan(t.P.GlideslopeDeg*math.Pi/180)*g.astern
		waveOff = low < -waveOffLowM || math.Abs(g.right) > waveOffRightM
	case g.astern < 600:
		waveOff = gs < -1.3 || math.Abs(lineup) > 5
	}
	if waveOff {
		p.waveOff = true
		return t.say(p, CallWaveOff, s.at)
	}
	if g.astern < callsUntilM {
		return ""
	}
	start := callsFromM
	if !p.ballAt.IsZero() {
		start = grooveStartM
	}
	if !p.askedBall && p.ballAt.IsZero() && g.astern < callTheBallM && g.astern > promptMinAstern {
		// Latch only once it is said: a deviation call a moment earlier holds the
		// 2 s gap, say() returns "", and a latch set first lost the prompt for
		// the whole pass (Raider 302, Day 2026-11-22 12:38, "Right for lineup"
		// at 1.5 nm swallowed "Hornet in the groove").
		if c := t.say(p, CallCallTheBall, s.at); c != "" {
			p.askedBall = true
			return c
		}
	}
	if gs > 0.7 {
		if p.highSince.IsZero() {
			p.highSince = s.at
		}
	} else {
		p.highSince = time.Time{}
	}
	if g.astern > start {
		return ""
	}
	// After "Hornet in the groove ... call the ball" the net is the pilot's: no
	// corrections until his ball call (or ballWaitFor with none), so one doesn't
	// step on it. Power in close still goes out (wave-off is decided above).
	if p.askedBall && p.ballAt.IsZero() && s.at.Sub(p.lastSaid[CallCallTheBall]) < ballWaitFor &&
		!(gs < -0.6 && g.astern < 1100) {
		return ""
	}
	lastPower := latest(p.lastSaid, CallPower, CallPowerUrgent, CallPowerSink, CallLowPower)
	// Easy with it: coming up through the glideslope fast after a power call.
	if !lastPower.IsZero() && s.at.Sub(lastPower) < 4*time.Second && rate > 0.6 && gs > -0.3 {
		return t.say(p, CallEasy, s.at)
	}
	switch {
	case gs < -0.6 && g.astern < 1100:
		switch {
		case gs < -1.0 && rate < -0.3:
			return t.say(p, CallPowerSink, s.at)
		case !lastPower.IsZero() && s.at.Sub(lastPower) < 3500*time.Millisecond:
			return t.say(p, CallPowerUrgent, s.at)
		}
		return t.say(p, CallPower, s.at)
	case gs < -0.6:
		return t.say(p, CallLowPower, s.at)
	case lineup < -3.0 && g.astern > 700:
		return t.say(p, CallLinedUpLeft, s.at)
	case lineup > 3.0 && g.astern > 700:
		return t.say(p, CallLinedUpRight, s.at)
	case lineup < -1.5:
		return t.say(p, CallRight, s.at)
	case lineup > 1.5:
		return t.say(p, CallLeft, s.at)
	case gs > 1.2:
		// Still high 3 s after being told: bring it down.
		if !p.lastSaid[CallHigh].IsZero() && s.at.Sub(p.highSince) > 3*time.Second {
			return t.say(p, CallHighBring, s.at)
		}
		return t.say(p, CallHigh, s.at)
	// The small calls match the grade: (H) is over 0.6 deg high, (LO) over
	// 0.3 low. Raider 302 (Jedi, Day 2026-11-28 13:47) flew 0.4-0.5 low from
	// the ball to the ramp, was graded (LO)IM (LO)IC LOAR for a 1 wire, and
	// heard nothing: the low call started at 0.6.
	case gs > 0.6:
		return t.say(p, CallLittleHigh, s.at)
	case gs < -0.35:
		return t.say(p, CallLittleLow, s.at)
	}
	if s.hasAoA && strings.Contains(strings.ToLower(p.Model), "fa-18") && g.astern < 1300 {
		switch {
		case s.aoa < hornetOnSpeed-2.0:
			return t.say(p, CallFast, s.at)
		case s.aoa > hornetOnSpeed+2.0:
			return t.say(p, CallSlow, s.at)
		}
	}
	return ""
}

// touchdownAstern is where a straight line through the last few airborne
// samples (hook 0 - 5.5 m) reaches deck level, kept between the last sample
// above the deck and this one on it; this sample's position if there are too
// few or the descent is flat.
func (t *Tracker) touchdownAstern(p *Pass) float64 {
	n := len(p.samples)
	cur := p.samples[n-1].g.astern
	above := cur
	for i := n - 2; i >= 0; i-- {
		if g := p.samples[i].g; g.height >= deckLevelM+0.3 {
			above = g.astern
			break
		}
	}
	var as, hs []float64
	for i := n - 2; i >= 0 && len(as) < 5; i-- {
		g := p.samples[i].g
		if g.astern > 120 {
			break
		}
		if g.height > 0 && g.height < 5.5 {
			as, hs = append(as, g.astern), append(hs, g.height)
		}
	}
	if len(as) < 2 {
		return cur
	}
	var ma, mh float64
	for i := range as {
		ma += as[i]
		mh += hs[i]
	}
	ma /= float64(len(as))
	mh /= float64(len(as))
	var num, den float64
	for i := range as {
		num += (as[i] - ma) * (hs[i] - mh)
		den += (as[i] - ma) * (as[i] - ma)
	}
	if den == 0 || num/den < 0.01 {
		return cur
	}
	return math.Max(cur, math.Min(above, ma+(deckLevelM-mh)/(num/den)))
}

// gsRate is how fast the jet is moving through the glideslope, degrees per
// second over about the last second (+ = going up).
func gsRate(ss []passSample) float64 {
	n := len(ss)
	if n < 2 {
		return 0
	}
	last := ss[n-1]
	for i := n - 2; i >= 0; i-- {
		if dt := last.at.Sub(ss[i].at).Seconds(); dt >= 0.9 {
			return (last.gs - ss[i].gs) / dt
		}
	}
	return 0
}

func latest(m map[Call]time.Time, cs ...Call) time.Time {
	var t time.Time
	for _, c := range cs {
		if m[c].After(t) {
			t = m[c]
		}
	}
	return t
}

// wireFwd is wire n (1-4) in metres forward of the hook touchdown point.
func (t *Tracker) wireFwd(n int) float64 {
	return t.P.WiresFromSternM[n-1] - t.P.HookTouchFromSternM
}

// WireFromStop is the wire whose run-out ends nearest where the jet stopped.
func (t *Tracker) WireFromStop(stopFwd float64) int {
	best, bestD := 0, math.MaxFloat64
	for n := 1; n <= 4; n++ {
		if d := math.Abs(stopFwd - trapRunoutM - t.wireFwd(n)); d < bestD {
			best, bestD = n, d
		}
	}
	return best
}

// passWire is a trap's wire: from where it stopped, else from the touch point.
func (t *Tracker) passWire(p *Pass) int {
	if p.outcome == "trap" && p.trapStopFwd > 0 {
		return t.WireFromStop(p.trapStopFwd)
	}
	if p.touchdown != nil {
		return t.EstimateWire(-p.touchdown.g.astern)
	}
	return 0
}

// EstimateWire guesses the wire from where the hook first touched: the first
// wire at or forward of the touchdown point (the hook skips along to it).
func (t *Tracker) EstimateWire(touchFwd float64) int {
	for n := 1; n <= 4; n++ {
		if t.wireFwd(n) >= touchFwd-2 {
			return n
		}
	}
	return 0
}

// segment means, the way an LSO grades a pass: X (start), IM, IC, AR.
var segments = []struct {
	name     string
	from, to float64
}{{"X", 2400, 1390}, {"IM", 1390, 740}, {"IC", 740, 370}, {"AR", 370, 0}}

const arRefM = 200.0

func (t *Tracker) finish(p *Pass) {
	delete(t.passes, p.Callsign)
	if len(p.samples) > 0 {
		if t.finishedAt == nil {
			t.finishedAt = make(map[string]time.Time)
		}
		t.finishedAt[p.Callsign] = p.samples[len(p.samples)-1].at
		if t.lastPassEnd == nil {
			t.lastPassEnd = make(map[string]time.Time)
		}
		t.lastPassEnd[p.Callsign] = p.samples[len(p.samples)-1].at
	}
	delete(t.prev, p.Callsign)
	if p.outcome == "trap" && len(p.samples) > 0 {
		t.lastTrap, t.lastTrapAt = p.Callsign, p.samples[len(p.samples)-1].at
	}
	if t.Done == nil {
		return
	}
	if t.OnTrack != nil {
		if tr := passTrack(p); tr != "" {
			t.OnTrack(p.Callsign, tr)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s): %s", p.Callsign, p.Model, p.outcome)
	if n := t.caseFor(p.Callsign); n >= 1 && n <= 3 {
		fmt.Fprintf(&b, ", case %s", strings.Repeat("I", n))
	}
	if g := t.Grade(p); g != "" {
		fmt.Fprintf(&b, ", grade %s", g)
	}
	if p.touchdown != nil {
		fwd := -p.touchdown.g.astern
		fmt.Fprintf(&b, ", hook touched %+.0f m from the aim point, %+.0f m right", fwd, p.touchdown.g.right)
		if w := t.passWire(p); w > 0 && p.outcome == "trap" {
			fmt.Fprintf(&b, ", est. %d wire", w)
		}
		if p.outcome == "trap" {
			fmt.Fprintf(&b, ", stopped %+.0f m", p.trapStopFwd)
		}
	}
	if p.hasRamp {
		fmt.Fprintf(&b, ", ramp %+.1f m", p.rampLow)
	}
	n := len(p.samples)
	if n > 1 {
		dur := p.samples[n-1].at.Sub(p.samples[0].at).Seconds()
		maxGap := 0.0
		for i := 1; i < n; i++ {
			if d := p.samples[i].at.Sub(p.samples[i-1].at).Seconds(); d > maxGap {
				maxGap = d
			}
		}
		fmt.Fprintf(&b, "; %d samples in %.0f s (max gap %.1f s)", n, dur, maxGap)
	}
	for _, seg := range segments {
		var gs, lu, aoa float64
		var k, ka int
		for _, s := range p.samples {
			if s.g.astern <= seg.from && s.g.astern > seg.to {
				gs += s.gs
				lu += s.lineup
				k++
				if s.hasAoA {
					aoa += s.aoa
					ka++
				}
			}
		}
		if k > 0 {
			fmt.Fprintf(&b, "; %s GS %+.1f° LU %+.1f°", seg.name, gs/float64(k), lu/float64(k))
			if ka > 0 {
				fmt.Fprintf(&b, " AoA %.1f", aoa/float64(ka))
			}
		}
	}
	end := p.rampAt
	if end.IsZero() && n > 0 {
		end = p.samples[n-1].at
	}
	if pt := t.pattern(p.Callsign, end); pt.String() != "" {
		fmt.Fprintf(&b, "; pattern: %s", pt)
		if f := pt.Faults(); len(f) > 0 {
			fmt.Fprintf(&b, " [%s]", strings.Join(f, "; "))
		}
	}
	if t.OnPattern != nil {
		if s := patternTrack(t.hist[p.Callsign]); s != "" {
			t.OnPattern(p.Callsign, s)
		}
	}
	delete(t.hist, p.Callsign)
	if len(p.calls) > 0 {
		fmt.Fprintf(&b, "; said: %s", strings.Join(p.calls, ", "))
	}
	t.Done(b.String())
}

// passTrack is the pass's groove for a pass card: up to 70 points of
// "metres astern:glideslope error:lineup error" (degrees, one decimal, kept
// within +/-9) then the speed over the deck (knots, relative to the ship) and the angle of attack
// (0 when Tacview has none), joined by "|", from 2,400 m out to the ramp.
func passTrack(p *Pass) string {
	var pts []passSample
	for _, s := range p.samples {
		if s.g.astern <= 2400 && s.g.astern > -20 {
			pts = append(pts, s)
		}
	}
	if len(pts) < 3 {
		return ""
	}
	step := 1
	if len(pts) > 70 {
		step = (len(pts) + 69) / 70
	}
	clip := func(v float64) float64 { return math.Max(-9, math.Min(9, v)) }
	var b strings.Builder
	for i := 0; i < len(pts); i += step {
		if b.Len() > 0 {
			b.WriteByte('|')
		}
		aoa := 0.0
		if pts[i].hasAoA {
			aoa = pts[i].aoa
		}
		fmt.Fprintf(&b, "%.0f:%.1f:%.1f:%.0f:%.1f", pts[i].g.astern, clip(pts[i].gs), clip(pts[i].lineup), pts[i].relSpeedKts, aoa)
	}
	return b.String()
}

// ShipKts is the carrier's speed in knots at the last sample, 0 before any.
func (t *Tracker) ShipKts() float64 { return t.shipKts }

// ShipHeading is the carrier's heading (degrees true) at the last sample, 0 before any.
func (t *Tracker) ShipHeading() float64 { return t.shipHeading }

// patternTrack is the jet's last minutes in the ship's frame for a pass card:
// up to 120 points of "metres astern of the ship:metres to port:feet:knots"
// joined by "|" (knots = ground speed since the previous point).
func patternTrack(h []patSample) string {
	if len(h) < 5 {
		return ""
	}
	step := 1
	if len(h) > 120 {
		step = (len(h) + 119) / 120
	}
	var b strings.Builder
	prev := -1
	for i := 0; i < len(h); i += step {
		if b.Len() > 0 {
			b.WriteByte('|')
		}
		kts := 0.0
		if prev >= 0 {
			if dt := h[i].at.Sub(h[prev].at).Seconds(); dt > 0 {
				kts = math.Hypot(h[i].aft-h[prev].aft, h[i].port-h[prev].port) / dt / mpsPerKt
			}
		}
		fmt.Fprintf(&b, "%.0f:%.0f:%.0f:%.0f", h[i].aft, h[i].port, h[i].ft, kts)
		prev = i
	}
	return b.String()
}

// segMeans is one segment's mean glideslope, lineup and AoA error.
type segMeans struct {
	name          string
	gs, lu, aoa   float64
	hasGS, hasAoA bool
}

func (t *Tracker) segMeans(p *Pass) []segMeans {
	var out []segMeans
	for _, seg := range segments {
		m := segMeans{name: seg.name}
		var n, na int
		for _, s := range p.samples {
			if s.g.astern <= seg.from && s.g.astern > seg.to {
				gs, lu := s.gs, s.lineup
				if seg.name == "AR" {
					// Degrees blow up over the ramp: take metres, as degrees
					// at 200 m (a jet 4 m right was "LUR" at the ramp).
					low := s.g.height - math.Tan(t.P.GlideslopeDeg*math.Pi/180)*s.g.astern
					gs, lu = math.Atan2(low, arRefM)*180/math.Pi, math.Atan2(s.g.right, arRefM)*180/math.Pi
				}
				m.gs += gs
				m.lu += lu
				n++
				if s.hasAoA {
					m.aoa += s.aoa
					na++
				}
			}
		}
		if n > 0 {
			m.gs /= float64(n)
			m.lu /= float64(n)
			m.hasGS = true
		}
		if na > 0 {
			m.aoa /= float64(na)
			m.hasAoA = true
		}
		out = append(out, m)
	}
	return out
}

// Grade is the pass in the DCS LSO's notation (Supercarrier guide, Landing):
// grade, errors with where they were (X, IM, IC, AR; "(H)" = a little high,
// "[BC]" = no ball call) and the wire. "" for a pass that never got to a
// trap, bolter or wave-off.
// Grade thresholds (operator 2026-11-06, "loosen the grading up a bit so it's
// easier to get a green OK"): this many big errors still earns an OK, one more
// is "(OK)", and this many or more is "---". 2026-11-09 "tighten it just a bit":
// 4 -> 3; 2026-11-24 "loosen the grading" (Kola traps): 1 / 3 -> 2 / 4. Was 0 / 3 (any big error was
// "(OK)", three was "---"), matched to seven DCS grades on 2026-10-17/18.
const (
	majorsStillOK = 2
	majorsNoGrade = 4
)

func (t *Tracker) Grade(p *Pass) string {
	var errs []string
	// majors counts the big errors. Seven passes with DCS's grade
	// (2026-10-17/18): "---" was a 1 wire or (once) four big errors, "(OK)"
	// one or two - LOAR alone was "(OK)", not "---". Three or more is "---".
	majors := 0
	hornet := strings.Contains(strings.ToLower(p.Model), "fa-18")
	for _, m := range t.segMeans(p) {
		if !m.hasGS {
			continue
		}
		add := func(code string, big bool) {
			// Lineup at X is only ever "a little": X starts while he is still
			// rolling out of the 180, and DCS never called it.
			if m.name == "X" && (code == "LUL" || code == "LUR") {
				big = false
			}
			if !big {
				errs = append(errs, "("+code+")"+m.name)
				return
			}
			errs = append(errs, code+m.name)
			majors++
		}
		switch {
		case m.name == "AR" && p.hasRamp && p.rampLow < rampLowM:
			add("LO", true)
		case m.gs > 1.2:
			add("H", true)
		case m.gs > 0.6:
			add("H", false)
		case m.gs < -0.6:
			add("LO", true)
		case m.gs < -0.3:
			add("LO", false)
		}
		switch {
		case m.lu < -1.5:
			add("LUL", true)
		case m.lu < -0.75:
			add("LUL", false)
		case m.lu > 1.5:
			add("LUR", true)
		case m.lu > 0.75:
			add("LUR", false)
		}
		if hornet && m.hasAoA {
			switch {
			case m.aoa < hornetOnSpeed-1.5:
				add("F", true)
			case m.aoa < hornetOnSpeed-0.75:
				add("F", false)
			case m.aoa > hornetOnSpeed+1.5:
				add("SLO", true)
			case m.aoa > hornetOnSpeed+0.75:
				add("SLO", false)
			}
		}
	}
	if p.ballAt.IsZero() {
		errs = append([]string{"[BC]"}, errs...)
	}
	with := func(g, extra string) string {
		parts := errs
		if extra != "" {
			parts = append(append([]string{}, errs...), extra)
		}
		if len(parts) == 0 {
			return g
		}
		return g + ": " + strings.Join(parts, " ")
	}
	// A waved-off pass is graded WO even if he landed anyway.
	switch outcome := p.outcome; {
	case p.waveOff || outcome == "wave off":
		if p.redDeck {
			return "WO (foul deck, no green deck)"
		}
		if p.foulDeck {
			return "WO (foul deck)"
		}
		return with("WO", "")
	case outcome == "bolter":
		// CQ LSO deck: a bolter from a pass that would have been no grade is
		// "--B" (2 points), not "B" (2.5).
		if majors >= majorsNoGrade {
			return with("--B", "")
		}
		return with("B", "")
	case outcome == "trap":
	default:
		return ""
	}
	wire := t.passWire(p)
	g := "OK"
	switch {
	case p.hasRamp && p.rampLow < rampCutM:
		g = "C" // far below the glide path at the ramp: unsafe
	case majors >= majorsNoGrade || wire == 1:
		g = "---"
	case majors > majorsStillOK:
		g = "(OK)"
	case len(errs) == 0 && wire == 3:
		g = "_OK_"
	}
	w := ""
	if wire > 0 {
		w = fmt.Sprintf("%d wire", wire)
	}
	return with(g, w)
}

// caseFor is the recovery case this jet is flying (0 = not known).
func (t *Tracker) caseFor(callsign string) int {
	if t.StraightIn != nil && t.StraightIn(callsign) {
		return 3
	}
	if t.Case == nil {
		return 0
	}
	return t.Case()
}
