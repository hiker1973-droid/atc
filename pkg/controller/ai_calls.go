package controller

import (
	"sort"
	"strings"
	"time"

	"github.com/paulmach/orb"
)

// AI flights on the tower frequency (operator 2026-12-30, Germany: "like the
// F15's A-10's or F4 talking to tower for airborne, taking off runway 27,
// request taxi ... just some theater while we are there waiting to take off").
//
// This side only watches: it turns what an AI flight really does on the field
// into at most three calls - request taxi, holding short, airborne - and only
// while a player is around to hear them. cmd/atc/tower_chatter.go voices them.
// Nothing here touches the tower's queues, so theatre never moves a real jet.

// AICallKind is what the AI flight is calling about.
type AICallKind string

const (
	AITaxi     AICallKind = "taxi"
	AIReady    AICallKind = "ready"
	AIAirborne AICallKind = "airborne"
)

// AICall is one call an AI flight would make now.
type AICall struct {
	Kind     AICallKind
	Callsign string // Tacview name of the lead, "HAWG 2-1"
	Spoken   string // "Hawg two one"
	Size     int    // jets in the flight
	Type     string // "A-10", or "" when unknown
	Follow   bool   // AIReady: other traffic is on the runway or ahead
	Runway   string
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
)

type aiFlight struct {
	said     map[AICallKind]bool
	onGround bool // seen on the field, so a later climb is a takeoff
	flown    bool // has been airborne: taxiing now is taxiing in
	size     int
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
	for name := range c.aiFlights {
		if flights[name] == nil {
			delete(c.aiFlights, name) // despawned: the next one is a new sortie
		}
	}

	var calls []AICall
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
		say := func(kind AICallKind, follow bool) {
			if f.said[kind] {
				return
			}
			f.said[kind] = true
			if !audience {
				return // it happened, nobody was there to hear it
			}
			spoken, _ := spokenLineCallsign(lead.Callsign)
			calls = append(calls, AICall{Kind: kind, Callsign: lead.Callsign, Spoken: spoken, Size: f.size,
				Type: spokenType(lead.UnitName), Follow: follow, Runway: s.ActiveRunway, At: now})
		}

		if agl > onGroundAGLFt {
			if f.onGround && !f.flown && dist <= aiAudienceNm && agl < aiAirborneMax {
				say(AIAirborne, false)
			}
			f.flown = true
			continue
		}
		if dist > aiFieldNm {
			continue
		}
		f.onGround = true
		if f.flown || lead.MovedAt.IsZero() {
			continue
		}
		along, off, _ := runwayFrame(dep, far, pt)
		onRunway := off <= runwayHalfWidthNm && along >= -runwayEndNm
		switch {
		case onRunway:
		case haversineNm(pt, dep) <= aiHoldNm:
			f.said[AITaxi] = true // too late to ask
			if !blocked {
				say(AIReady, c.trafficAheadOfAI(name, lead, dep, far, elev, now))
			}
		case now.Sub(lead.MovedAt) <= aiMovingFor:
			say(AITaxi, false)
		}
	}
	sort.Slice(calls, func(i, j int) bool { return calls[i].Callsign < calls[j].Callsign })
	return calls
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
