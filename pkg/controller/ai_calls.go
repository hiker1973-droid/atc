package controller

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/composer"
)

// AI flights on the tower frequency (operator 2026-12-30, Germany: "like the
// F15's A-10's or F4 talking to tower for airborne, taking off runway 27,
// request taxi ... just some theater while we are there waiting to take off").
//
// This side only watches: it turns what an AI flight really does on the field
// into the calls a player makes - startup, taxi, holding short, airborne and
// clear of the active - and the tower's own handoff at the departure distance
// (operator 2026-12-31: "have them do the same cadence that I do as well as
// have ATC hand them a departure angels"), only while a player is around to
// hear them. cmd/atc/tower_chatter.go voices them.
// Nothing here touches the tower's queues, so theatre never moves a real jet.

// AICallKind is what the AI flight is calling about.
type AICallKind string

const (
	AIStartup  AICallKind = "startup"
	AITaxi     AICallKind = "taxi"
	AIReady    AICallKind = "ready"
	AIAirborne AICallKind = "airborne"
	AIClear    AICallKind = "clear"   // the last jet of a flight is off: active clear
	AIHandoff  AICallKind = "handoff" // the tower's call; the flight says nothing
)

// AICall is one call an AI flight would make now.
type AICall struct {
	Kind     AICallKind
	Callsign string // Tacview name of the lead, "HAWG 2-1"
	Spoken   string // "Hawg two one"
	Size     int    // jets in the flight
	Type     string // "A-10", or "" when unknown
	LinedUp  bool   // AIReady: already on the runway, waiting
	Wake     string // AIReady: wake turbulence caution, "" for none
	Follow   bool   // AIReady: other traffic is on the runway or ahead
	Clear    bool   // AIAirborne: nobody of the flight is still to take off
	Runway   string
	Heading  int // AIAirborne: magnetic to its first route point, 1-360 to the nearest 10; 0 = not known
	Angels   int // AIAirborne: assigned; AIHandoff: what it is passing
	DistNm   int // the field's departure distance
	At       time.Time
}

const (
	aiAudienceNm   = 5.0  // a player this close hears the field's traffic
	aiFieldNm      = 2.5  // on the airfield
	aiHoldNm       = 0.17 // at the hold: ~300 m from the threshold
	aiInboundNm    = 5.0  // no AI takeoff clearance with a player this close in
	aiMovingFor    = 20 * time.Second
	aiAirborneMax  = 3000.0 // ft above the field; higher is not just airborne
	aiPlayerMemory = 30 * time.Minute
	// Tacview does not show engines starting: parked flights ask one at a time,
	// smallest first, once a player has been there a moment.
	aiStartupAfter = 30 * time.Second
	aiStartupGap   = 25 * time.Second
)

// AIRoute is where a mission sends an AI jet first.
type AIRoute struct {
	To    orb.Point
	AltFt float64
}

// SetAIRoutes takes the loaded mission's first legs, by unit name or group key.
func (c *ATCController) SetAIRoutes(r map[string]AIRoute) {
	c.allPositionsMu.Lock()
	defer c.allPositionsMu.Unlock()
	c.aiRoutes = r
}

// SetPlayerRoute says which entry of SetAIRoutes a player's flight follows.
func (c *ATCController) SetPlayerRoute(callsign, key string) {
	c.allPositionsMu.Lock()
	defer c.allPositionsMu.Unlock()
	if c.playerRoute == nil {
		c.playerRoute = map[string]string{}
	}
	c.playerRoute[callsign] = key
}

// headingTo is magnetic, 10 to 360, to the nearest 10.
func (c *ATCController) headingTo(from, to orb.Point) int {
	return (int(math.Round(c.ToMagnetic(bearingDegFromTo(from, to))/10))+35)%36*10 + 10
}

// playerDepartureHeading is toward the first leg of the player's own route, 0
// when the mission gives none or Tacview does not show the jet.
func (c *ATCController) playerDepartureHeading(callsign string) int {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	ct := c.lookupContact(callsign)
	if ct == nil || ct.Gone {
		return 0
	}
	r, ok := c.aiRoutes[c.playerRoute[ct.Callsign]]
	if !ok {
		return 0
	}
	return c.headingTo(orb.Point{ct.Lon, ct.Lat}, r.To)
}

type aiFlight struct {
	said     map[AICallKind]bool
	onGround bool      // seen on the field, so a later climb is a takeoff
	flown    bool      // has been airborne: taxiing now is taxiing in
	departed bool      // took off from here, seen doing it
	cleared  time.Time // its takeoff clearance, zero = none yet
	size     int
	lastOff  string // the jet last seen on the ground before the flight left
}

// PollAICalls returns the calls AI flights at this field would make now, each
// once per flight and sortie. Needs surveyed runway ends.
func (c *ATCController) PollAICalls(now time.Time) []AICall {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.airfieldState
	dep, far, ok := c.activeRunwayEnds(s)
	if !ok {
		return nil
	}
	blocked := c.playerNeedsRunway()

	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	if now.Sub(c.lastFeedAt) > contactFreshFor {
		return nil
	}
	elev := float64(s.Airfield.ElevationFt)
	flights := map[string][]*TacviewContact{}
	audience := false
	for key, ct := range c.allPositions {
		if ct.Gone || !strings.HasPrefix(ct.ObjType, "Air") {
			continue
		}
		dist := haversineNm(orb.Point{ct.Lon, ct.Lat}, s.Airfield.Center)
		if c.players[key] {
			if dist <= aiAudienceNm && now.Sub(ct.UpdatedAt) < aiPlayerMemory {
				audience = true
			}
			continue
		}
		_, flight := spokenLineCallsign(key)
		if strings.Contains(ct.ObjType, "Rotorcraft") || !strings.Contains(key, "-") || flight == "" {
			continue
		}
		flights[flight] = append(flights[flight], ct)
	}
	if c.aiFlights == nil {
		c.aiFlights = map[string]*aiFlight{}
	}
	if !audience {
		c.aiAudienceSince = time.Time{}
	} else if c.aiAudienceSince.IsZero() {
		c.aiAudienceSince = now
	}
	departNm := s.Airfield.DepartureDistNm
	if departNm <= 0 {
		departNm = defaultDepartureDistNm
	}
	for name := range c.aiFlights {
		if flights[name] == nil {
			delete(c.aiFlights, name) // despawned: the next one is a new sortie
		}
	}

	var calls []AICall
	var parked []AICall // could ask for startup now
	for name, jets := range flights {
		sort.Slice(jets, func(i, j int) bool { return jets[i].Callsign < jets[j].Callsign })
		lead := jets[0]
		f := c.aiFlights[name]
		if f == nil {
			f = &aiFlight{said: map[AICallKind]bool{}}
			c.aiFlights[name] = f
		}
		if len(jets) > f.size {
			f.size = len(jets)
		}
		pt := orb.Point{lead.Lon, lead.Lat}
		agl := lead.AltFt - elev
		dist := haversineNm(pt, s.Airfield.Center)
		spoken, _ := spokenLineCallsign(lead.Callsign)
		call := AICall{Callsign: lead.Callsign, Spoken: spoken, Size: f.size, Type: spokenType(lead.UnitName),
			Runway: s.ActiveRunway, DistNm: departNm, At: now}
		say := func(kind AICallKind) {
			if f.said[kind] {
				return
			}
			f.said[kind] = true
			if !audience {
				return // it happened, nobody was there to hear it
			}
			call.Kind = kind
			if kind == AIAirborne { // successive departures get different angels
				call.Angels = 3 + c.aiAngels%4
				c.aiAngels++
				// What the mission has it do, so the jet does as it is told.
				if r, ok := c.aiRoutes[lead.Callsign]; ok {
					call.Heading = c.headingTo(pt, r.To)
					if a := int(math.Round(r.AltFt / 1000)); a >= 2 {
						call.Angels = a
					}
				}
			}
			calls = append(calls, call)
		}

		grounded := ""
		for _, ct := range jets {
			if ct.AltFt-elev <= onGroundAGLFt {
				grounded = ct.Callsign
			}
		}
		if grounded != "" {
			f.lastOff = grounded
		}

		if agl > onGroundAGLFt {
			if f.onGround && !f.flown && dist <= aiAudienceNm && agl < aiAirborneMax {
				f.departed = true
			}
			f.flown = true
			if !f.departed {
				continue
			}
			// The lead calls airborne at once and gets its heading; the active is
			// clear when the last of them is off, and that jet says so (Bodo
			// 2027-01-01: flights of four never called it, and Hammer 3 called it
			// with a wingman still to go).
			if !f.said[AIAirborne] {
				call.Clear = grounded == ""
				f.said[AIClear] = call.Clear
				say(AIAirborne)
			} else if !f.said[AIClear] && grounded == "" {
				if f.lastOff != "" {
					call.Callsign = f.lastOff
					call.Spoken, _ = spokenLineCallsign(f.lastOff)
				}
				say(AIClear)
			} else if dist >= float64(departNm) && agl >= departMinAGLFt {
				call.Angels = max(1, int(math.Round(lead.AltFt/1000)))
				say(AIHandoff)
			}
			continue
		}
		if dist > aiFieldNm {
			continue
		}
		f.onGround = true
		if f.flown {
			continue
		}
		if lead.MovedAt.IsZero() {
			if !f.said[AIStartup] && now.Sub(lead.FirstSeenAt) >= aiStartupAfter {
				call.Kind = AIStartup
				parked = append(parked, call)
			}
			continue
		}
		f.said[AIStartup] = true // rolling: too late to ask
		along, off, _ := runwayFrame(dep, far, pt)
		onRunway := off <= runwayHalfWidthNm && along >= -runwayEndNm
		switch {
		case onRunway && (along >= lineupNm || f.said[AIReady]):
		case onRunway, haversineNm(pt, dep) <= aiHoldNm:
			f.said[AITaxi] = true // too late to ask
			if !blocked && !c.aiMustWait(name, lead, dep, elev, now) {
				f.cleared = now
				call.LinedUp = onRunway
				call.Follow = c.trafficAheadOfAI(name, lead, dep, far, elev, now)
				call.Wake = c.wakeFor(lead.Callsign)
				say(AIReady)
			}
		case now.Sub(lead.MovedAt) <= aiMovingFor:
			say(AITaxi)
		}
	}
	if len(parked) > 0 && audience && now.Sub(c.aiAudienceSince) >= aiStartupAfter && now.Sub(c.aiStartupAt) >= aiStartupGap {
		sort.Slice(parked, func(i, j int) bool {
			if parked[i].Size != parked[j].Size {
				return parked[i].Size < parked[j].Size
			}
			return parked[i].Callsign < parked[j].Callsign
		})
		_, flight := spokenLineCallsign(parked[0].Callsign)
		c.aiFlights[flight].said[AIStartup] = true
		c.aiStartupAt = now
		calls = append(calls, parked[0])
	}
	sort.Slice(calls, func(i, j int) bool { return calls[i].Callsign < calls[j].Callsign })
	return calls
}

// AIStillParked is checked just before a startup call goes out.
func (c *ATCController) AIStillParked(callsign string) bool {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	ct := c.allPositions[callsign]
	return ct != nil && !ct.Gone && ct.MovedAt.IsZero()
}

// AIWeather is the wind and altimeter as the tower says them, and the field's
// handoff, for the tower's answers to AI flights.
func (c *ATCController) AIWeather() (wind, altimeter, handoff string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.airfieldState
	// No channel: presets differ by jet and this is not said to a player.
	return composer.SpokenWind(s.WindFromMag, s.WindKts), composer.SpokenAltimeter(s.AltimeterInHg),
		composer.SpokenHandoff(s.Airfield.HandoffCallsign, s.Airfield.HandoffFreqMHz)
}

// AIReadyStillOK is checked just before a holding-short call goes out: the jet
// has not started its roll and no player has come to need the runway.
func (c *ATCController) AIReadyStillOK(callsign string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	dep, far, ok := c.activeRunwayEnds(c.airfieldState)
	if !ok || c.playerNeedsRunway() {
		return false
	}
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	ct := c.allPositions[callsign]
	if ct == nil || ct.Gone {
		return false
	}
	_, flight := spokenLineCallsign(callsign)
	if c.aiMustWait(flight, ct, dep, float64(c.airfieldState.Airfield.ElevationFt), time.Now()) {
		return false
	}
	along, off, _ := runwayFrame(dep, far, orb.Point{ct.Lon, ct.Lat})
	return off > runwayHalfWidthNm || along < lineupNm
}

// playerNeedsRunway: a player is lined up, cleared and not yet off the ground,
// or close in to land. Clearing an AI jet out loud then would sound wrong and
// could be taken for the player's own clearance. Caller holds c.mu.
func (c *ATCController) playerNeedsRunway() bool {
	s := c.airfieldState
	if s.LinedUpDeparture("", time.Now()) != nil || len(s.InboundsWithinNm(aiInboundNm)) > 0 {
		return true
	}
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	for _, ac := range s.ActiveDepartures() {
		if ct := c.lookupContact(ac.Callsign); ct == nil || ct.AltFt-float64(s.Airfield.ElevationFt) <= onGroundAGLFt {
			return true
		}
	}
	return false
}

// aiMustWait: no clearance for this AI flight yet. Either a player is held at
// the runway and this flight is not one he was told to wait for, or another AI
// flight is in front of it (2027-01-01: three times the second in line was
// cleared and the first took off), or a flight
// already cleared still has a jet that has not started its roll (Bodo
// 2027-01-01: three flights held a clearance at once, one of them over Raider
// 302 holding as number three). Caller holds c.mu and allPositionsMu.
func (c *ATCController) aiMustWait(flight string, lead *TacviewContact, dep orb.Point, elev float64, now time.Time) bool {
	leadDist := haversineNm(orb.Point{lead.Lon, lead.Lat}, dep)
	waiting := func(ct *TacviewContact) (float64, bool) { // on the ground by the threshold, not rolling
		d := haversineNm(orb.Point{ct.Lon, ct.Lat}, dep)
		return d, !ct.Gone && ct.AltFt-elev <= onGroundAGLFt && d <= lineRadiusNm && now.Sub(ct.MovedAt) <= lineIdle
	}
	for _, ac := range c.airfieldState.GetDepartureQueueSnapshot() {
		if !ac.HoldingShort || ac.TakeoffCleared {
			continue
		}
		if ct := c.lookupContact(ac.Callsign); ct != nil {
			// Nearer the threshold is ahead of him, as in departureLineAhead.
			if d, ok := waiting(ct); ok && leadDist >= d-lineMarginNm {
				return true
			}
		}
	}
	for key, ct := range c.allPositions {
		_, other := spokenLineCallsign(key)
		if other == "" || other == flight || c.players[key] {
			continue
		}
		f := c.aiFlights[other]
		if f == nil || !strings.HasPrefix(ct.ObjType, "Air") || strings.Contains(ct.ObjType, "Rotorcraft") {
			continue
		}
		if f.cleared.IsZero() && !f.flown {
			if d, ok := waiting(ct); ok && d < leadDist-lineMarginNm && !c.onActiveRunway(lead, dep) {
				return true
			}
			continue
		}
		if f.cleared.IsZero() || now.Sub(f.cleared) > lineIdle {
			continue
		}
		if _, ok := waiting(ct); ok {
			rolling := false
			if _, far, have := c.activeRunwayEnds(c.airfieldState); have {
				along, off, _ := runwayFrame(dep, far, orb.Point{ct.Lon, ct.Lat})
				rolling = off <= runwayHalfWidthNm && along > lineupNm
			}
			if !rolling {
				return true
			}
		}
	}
	return false
}

// onActiveRunway: on the runway, so first whatever the distances say.
func (c *ATCController) onActiveRunway(ct *TacviewContact, dep orb.Point) bool {
	_, far, ok := c.activeRunwayEnds(c.airfieldState)
	if !ok {
		return false
	}
	along, off, _ := runwayFrame(dep, far, orb.Point{ct.Lon, ct.Lat})
	return off <= runwayHalfWidthNm && along >= -runwayEndNm
}

// trafficAheadOfAI: a jet of another flight is on the runway or nearer the
// threshold. Caller holds allPositionsMu.
func (c *ATCController) trafficAheadOfAI(flight string, lead *TacviewContact, dep, far orb.Point, elev float64, now time.Time) bool {
	leadDist := haversineNm(orb.Point{lead.Lon, lead.Lat}, dep)
	for key, ct := range c.allPositions {
		if _, fl := spokenLineCallsign(key); fl == flight || ct.Gone || !strings.HasPrefix(ct.ObjType, "Air") ||
			ct.AltFt-elev > onGroundAGLFt || now.Sub(ct.MovedAt) > lineIdle {
			continue
		}
		pt := orb.Point{ct.Lon, ct.Lat}
		along, off, length := runwayFrame(dep, far, pt)
		if (off <= runwayHalfWidthNm && along >= -runwayEndNm && along <= length+runwayEndNm) ||
			haversineNm(pt, dep) < leadDist-lineMarginNm {
			return true
		}
	}
	return false
}
