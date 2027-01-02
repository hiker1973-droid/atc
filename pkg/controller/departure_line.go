package controller

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/paulmach/orb"
	"github.com/rs/zerolog/log"

	"github.com/vsfg7/atc/pkg/state"
)

// Departure line (operator 2026-12-30: three AI A-10s were ahead of Raider 302
// at Ramstein and the tower lined it up and cleared it). The tower's own queue
// only holds jets that called on the radio, so AI traffic, and anyone silent,
// was invisible to a takeoff clearance. This looks at Tacview instead: a jet on
// the active runway, or taxiing or waiting nearer its threshold than the
// caller, holds the caller short with its number in line. checkConflicts clears
// it once they have gone.

const (
	// lineRadiusNm: caller and traffic must both be this close to the
	// departure threshold to be compared as a line.
	lineRadiusNm = 0.5
	// lineMarginNm: traffic must be nearer than the caller by this much; two
	// jets side by side at the hold are not ahead of each other.
	lineMarginNm = 0.01
	// runwayHalfWidthNm is ~28 m either side of the centreline: the pavement,
	// and clear of the hold lines (Ramstein's inner one is ~39 m off).
	runwayHalfWidthNm = 0.015
	// runwayEndNm extends the runway box past each threshold.
	runwayEndNm = 0.03
	// lineupNm down the runway a jet is rolling, not lining up.
	lineupNm = 0.15
	// lineIdle drops a jet that has not moved for this long: parked alert
	// jets near the hold and stuck AI must not hold departures for ever.
	lineIdle = 5 * time.Minute
	// movedNm (~20 m) from the anchor counts as movement.
	movedNm = 0.011
)

type lineTraffic struct {
	callsign string
	objName  string
	// rolling: on the runway past the lineup point, taking off or landing. It
	// holds the caller but is not in the line, so it takes no number.
	rolling bool
	distNm  float64 // from the departure threshold
}

// SetDepartureLine turns the departure-line check on or off (--departure-line).
func (c *ATCController) SetDepartureLine(enabled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.departureLine = enabled
}

// MarkGone records that Tacview removed callsign's object. The contact stays
// for the other lookups; its next position update clears the mark.
func (c *ATCController) MarkGone(callsign string) {
	c.allPositionsMu.Lock()
	defer c.allPositionsMu.Unlock()
	if ct := c.allPositions[callsign]; ct != nil {
		ct.Gone = true
	}
}

// NewMission drops what the last mission left behind. DCS closes the Tacview
// link on a restart without removing its objects, so without this the same AI
// flights count as having made their calls already (Night, 2026-12-31).
func (c *ATCController) NewMission() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.allPositionsMu.Lock()
	defer c.allPositionsMu.Unlock()
	for _, ct := range c.allPositions {
		ct.Gone = true
	}
	c.aiFlights = nil
	c.wake = wakeMark{}
	c.aiAudienceSince, c.aiStartupAt = time.Time{}, time.Time{}
}

// noteGroundMovement keeps the last-moved time. Caller holds allPositionsMu.
func (ct *TacviewContact) noteGroundMovement(now time.Time) {
	pt := orb.Point{ct.Lon, ct.Lat}
	if ct.FirstSeenAt.IsZero() || ct.Gone {
		ct.FirstSeenAt, ct.MovedAt, ct.anchor, ct.Gone = now, time.Time{}, pt, false
		return
	}
	if haversineNm(ct.anchor, pt) >= movedNm {
		ct.anchor, ct.MovedAt = pt, now
	}
}

// runwayFrame places pt relative to the runway: along from the departure
// threshold toward the far end, and off the centreline, both in nm.
func runwayFrame(dep, far, pt orb.Point) (along, off, length float64) {
	k := math.Cos(dep[1] * math.Pi / 180)
	dx, dy := (far[0]-dep[0])*60*k, (far[1]-dep[1])*60
	px, py := (pt[0]-dep[0])*60*k, (pt[1]-dep[1])*60
	length = math.Hypot(dx, dy)
	if length == 0 {
		return 0, math.Inf(1), 0
	}
	return (px*dx + py*dy) / length, math.Abs(px*dy-py*dx) / length, length
}

// activeRunwayEnds is the active runway's departure threshold and its far end;
// false without surveyed runway ends.
func (c *ATCController) activeRunwayEnds(s *state.AirfieldState) (dep, far orb.Point, ok bool) {
	if !s.Airfield.RunwaySurveyed {
		return dep, far, false
	}
	for _, p := range s.Airfield.RunwayPairs {
		switch s.ActiveRunway {
		case p.Primary.Designator:
			return p.Primary.ThresholdLatLon, p.Reciprocal.ThresholdLatLon, true
		case p.Reciprocal.Designator:
			return p.Reciprocal.ThresholdLatLon, p.Primary.ThresholdLatLon, true
		}
	}
	return dep, far, false
}

// departureLineAhead lists the traffic callsign has to wait for: on the active
// runway, or in the line nearer the threshold. Fails open (nil) without
// Tacview or surveyed runway ends. Caller holds c.mu.
func (c *ATCController) departureLineAhead(callsign string, s *state.AirfieldState) []lineTraffic {
	if !c.departureLine {
		return nil
	}
	dep, far, ok := c.activeRunwayEnds(s)
	if !ok {
		return nil
	}
	// Jets still queued by radio are sequenced by the tower's own queue.
	// Counting them here too could hold two jets for each other.
	queued := map[string]bool{}
	for _, q := range s.GetDepartureQueueSnapshot() {
		queued[compactCallsign(q.Callsign)] = true
	}

	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	now := time.Now()
	if now.Sub(c.lastFeedAt) > contactFreshFor {
		return nil // feed is down: these positions are history
	}
	onRunway := func(pt orb.Point) (bool, float64) {
		along, off, length := runwayFrame(dep, far, pt)
		return off <= runwayHalfWidthNm && along >= -runwayEndNm && along <= length+runwayEndNm, along
	}

	self := c.lookupContact(callsign)
	selfOnRunway, selfAlong, selfDist := false, 0.0, math.Inf(1)
	if self != nil {
		pt := orb.Point{self.Lon, self.Lat}
		selfOnRunway, selfAlong = onRunway(pt)
		selfDist = haversineNm(pt, dep)
	}

	var ahead []lineTraffic
	for key, ct := range c.allPositions {
		if ct == self || ct.Gone || !strings.HasPrefix(ct.ObjType, "Air") ||
			ct.AltFt-float64(s.Airfield.ElevationFt) > onGroundAGLFt {
			continue
		}
		if queued[compactCallsign(key)] || compactCallsign(key) == compactCallsign(callsign) {
			continue
		}
		pt := orb.Point{ct.Lon, ct.Lat}
		on, along := onRunway(pt)
		dist := haversineNm(pt, dep)
		if !on && dist > lineRadiusNm {
			continue
		}
		if c.isFlightWingman(key, pt) && !otherNumberedFlight(key, callsign) {
			continue
		}
		moved := ct.MovedAt
		if on && moved.IsZero() {
			moved = ct.FirstSeenAt // spawned on the runway
		}
		if now.Sub(moved) > lineIdle {
			continue
		}
		switch {
		case selfOnRunway:
			// Lined up: only traffic further down the runway matters.
			if !on || along <= selfAlong+lineMarginNm {
				continue
			}
		case on:
		case self == nil || selfDist > lineRadiusNm:
			continue // cannot place the caller in the line
		case strings.Contains(ct.ObjType, "Rotorcraft"):
			continue // helicopters do not queue for the runway
		case dist >= selfDist-lineMarginNm:
			continue
		}
		ahead = append(ahead, lineTraffic{callsign: key, objName: ct.UnitName, rolling: on && along > lineupNm, distNm: dist})
	}
	sort.Slice(ahead, func(i, j int) bool { return ahead[i].distNm < ahead[j].distNm })
	return ahead
}

// otherNumberedFlight: key is a jet of a numbered flight ("DODGE 2-4") that is
// not callsign's own. A lead who calls "flight of two" without naming the
// wingman has every jet near it taken for that wingman, and Dodge and Hawg at
// the hold in front of Raider 302 did not count (replay of Bodo 2027-01-01).
func otherNumberedFlight(key, callsign string) bool {
	m := lineCallsignRe.FindStringSubmatch(strings.TrimSpace(key))
	if m == nil || m[2] == "" {
		return false
	}
	_, theirs := spokenLineCallsign(key)
	_, own := spokenLineCallsign(callsign)
	return theirs != own
}

// holdForDepartureLine holds callsign short behind the traffic ahead of it and
// gives its number, or returns "". Caller holds c.mu.
func (c *ATCController) holdForDepartureLine(callsign string, ac *state.AircraftState, s *state.AirfieldState) string {
	ahead := c.departureLineAhead(callsign, s)
	if len(ahead) == 0 {
		return ""
	}
	s.EnqueueDeparture(ac) // idempotent; checkConflicts releases it
	names := make([]string, 0, len(ahead))
	var line []lineTraffic
	for _, t := range ahead {
		names = append(names, t.callsign)
		if !t.rolling {
			line = append(line, t)
		}
	}
	number := len(line) + 1
	if pos := s.DeparturePosition(callsign); pos > 1 {
		number += pos - 1
	}
	log.Info().Str("callsign", callsign).Strs("traffic", names).Int("number", number).
		Msg("departure held — traffic on the runway or ahead in line")
	where := "ahead of you"
	if len(line) == 0 {
		line, where = ahead, "on the runway"
	}
	return c.composer.HoldShortForLine(callsign, s.ActiveRunway, number, describeLine(line)+", "+where)
}

// lineCallsignRe is a callsign worth saying: "HAWG 2-2" (name, flight, jet) or
// a modex, "Raider 302". Mission-editor names ("RED SU-27 CAP-1") are not.
var lineCallsignRe = regexp.MustCompile(`^([A-Za-z]+) ?(?:(\d{1,2})-(\d)|(\d{2,3}))$`)

var lineCounts = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}

func lineCount(n int) string {
	if n < len(lineCounts) {
		return lineCounts[n]
	}
	return strconv.Itoa(n)
}

// spokenLineCallsign is "Hawg two two" for "HAWG 2-2", and the flight it
// belongs to ("HAWG 2"); both empty when the name is not a callsign.
func spokenLineCallsign(cs string) (spoken, flight string) {
	m := lineCallsignRe.FindStringSubmatch(strings.TrimSpace(cs))
	if m == nil {
		return "", ""
	}
	spoken = strings.ToUpper(m[1][:1]) + strings.ToLower(m[1][1:])
	for _, d := range m[2] + m[3] + m[4] {
		spoken += " " + lineCounts[d-'0']
	}
	if m[2] != "" {
		return spoken, strings.ToUpper(m[1]) + " " + m[2]
	}
	return spoken, strings.ToUpper(cs) // a modex: each player is on its own
}

// describeLine says who is ahead, front of the line first (operator
// 2026-12-30: "like Flight of 3 Hawg 1-2 ahead of you"): "flight of three
// A-10s, Hawg two two". A flight goes by its front jet. With more than two
// flights it is the total and the jet to follow, which is the last in line.
func describeLine(line []lineTraffic) string {
	type group struct {
		lead  string
		types map[string]bool
		typ   string
		n     int
	}
	var groups []*group
	byFlight := map[string]*group{}
	for _, t := range line {
		cs, flight := spokenLineCallsign(t.callsign)
		typ := spokenType(t.objName)
		if cs == "" {
			flight = "type " + typ // unnamed traffic is counted by type
		}
		g := byFlight[flight]
		if g == nil {
			g = &group{lead: cs, types: map[string]bool{}, typ: typ}
			byFlight[flight] = g
			groups = append(groups, g)
		}
		g.types[typ] = true
		g.n++
	}
	if len(groups) > 2 {
		out := lineCount(len(line)) + " aircraft"
		if cs, _ := spokenLineCallsign(line[len(line)-1].callsign); cs != "" {
			out += ", follow " + cs
		}
		return out
	}
	parts := make([]string, 0, len(groups))
	for _, g := range groups {
		typ := g.typ
		if len(g.types) > 1 {
			typ = ""
		}
		plural := " aircraft"
		if typ != "" {
			plural = " " + typ + "s"
		}
		var p string
		switch {
		case g.n > 1 && g.lead != "":
			p = "flight of " + lineCount(g.n) + plural + ", " + g.lead
		case g.n > 1:
			p = lineCount(g.n) + plural
		case typ != "":
			p = "one " + typ
		default:
			p = "one aircraft"
		}
		if g.n == 1 && g.lead != "" {
			p += ", " + g.lead
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ", and ")
}

// spokenTypes: DCS type-name prefix -> what the tower says. Others are "aircraft".
var spokenTypes = [][2]string{
	{"A-10", "A-10"}, {"A-6", "A-6"}, {"A6E", "A-6"}, {"FA-18", "F-18"}, {"F/A-18", "F-18"}, {"F-16", "F-16"}, {"F-15", "F-15"},
	{"F-14", "F-14"}, {"F-4", "F-4"}, {"F-5", "F-5"}, {"AV8B", "Harrier"}, {"C-130", "C-130"},
	{"C-17", "C-17"}, {"KC-135", "KC-135"}, {"KC135", "KC-135"}, {"E-3", "E-3"}, {"E-2", "E-2"},
	{"S-3", "S-3"}, {"B-52", "B-52"}, {"B-1", "B-1"}, {"M-2000", "Mirage"}, {"Mirage", "Mirage"},
	{"Tornado", "Tornado"},
}

func spokenType(objName string) string {
	for _, t := range spokenTypes {
		if strings.HasPrefix(objName, t[0]) {
			return t[1]
		}
	}
	return ""
}
