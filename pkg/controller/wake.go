package controller

import (
	"strings"
	"time"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/composer"
)

// Wake turbulence (operator 2027-01-01): a takeoff or landing clearance given
// soon after a heavy used the runway says so. A caution only, nobody is held.

const (
	wakeLasts  = 3 * time.Minute
	wakeNearNm = 3.0    // low and this close: it has just left the runway or is about to land
	wakeMaxAGL = 1500.0 // ft
)

// heavyTypes: DCS type-name prefix -> as spoken, "" when it has no short name.
var heavyTypes = [][2]string{
	{"KC-135", "KC-135"}, {"KC135", "KC-135"}, {"KC-10", "KC-10"}, {"C-17", "C-17"}, {"C-5", "C-5"}, {"E-3", "E-3"},
	{"B-52", "B-52"}, {"B-1", "B-1"}, {"IL-76", "Ilyushin"}, {"IL-78", "Ilyushin"}, {"A-50", "A-50"},
	{"Tu-95", ""}, {"Tu-142", ""}, {"Tu-160", ""}, {"Tu-22M", ""},
}

func heavyType(unitName string) (spoken string, heavy bool) {
	for _, t := range heavyTypes {
		if strings.HasPrefix(unitName, t[0]) {
			return t[1], true
		}
	}
	return "", false
}

type wakeMark struct {
	callsign, typ string
	at            time.Time
}

// noteWake remembers a heavy flying low by the field. Caller holds allPositionsMu.
func (c *ATCController) noteWake(ct *TacviewContact) {
	typ, heavy := heavyType(ct.UnitName)
	if !heavy || c.airfieldState == nil || c.airfieldState.Airfield == nil {
		return
	}
	af := c.airfieldState.Airfield
	agl := ct.AltFt - float64(af.ElevationFt)
	if agl > onGroundAGLFt && agl <= wakeMaxAGL && haversineNm(orb.Point{ct.Lon, ct.Lat}, af.Center) <= wakeNearNm {
		c.wake = wakeMark{ct.Callsign, typ, ct.UpdatedAt}
	}
}

// wakeFor is the caution for callsign, "" when there is none. Caller holds
// allPositionsMu for reading.
func (c *ATCController) wakeFor(callsign string) string {
	if typ, ok := c.heavyRolling(callsign); ok {
		return composer.SpokenWake(typ)
	}
	if c.wake.at.IsZero() || time.Since(c.wake.at) > wakeLasts || compactCallsign(c.wake.callsign) == compactCallsign(callsign) {
		return ""
	}
	return composer.SpokenWake(c.wake.typ)
}

// withWake adds the caution to a takeoff or landing clearance.
func (c *ATCController) withWake(callsign, clearance string) string {
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	return c.composer.InsertCaution(callsign, clearance, c.wakeFor(callsign))
}

// heavyRolling: a heavy is on its takeoff roll. The jet cleared behind it got no
// caution, as it was not in the air yet (Ramstein 2027-01-01, Venom behind
// Shell). Caller holds allPositionsMu for reading.
func (c *ATCController) heavyRolling(callsign string) (string, bool) {
	dep, far, ok := c.activeRunwayEnds(c.airfieldState)
	if !ok {
		return "", false
	}
	for key, ct := range c.allPositions {
		typ, heavy := heavyType(ct.UnitName)
		if !heavy || ct.Gone || compactCallsign(key) == compactCallsign(callsign) || time.Since(ct.MovedAt) > time.Minute ||
			ct.AltFt-float64(c.airfieldState.Airfield.ElevationFt) > onGroundAGLFt {
			continue
		}
		if along, off, length := runwayFrame(dep, far, orb.Point{ct.Lon, ct.Lat}); off <= runwayHalfWidthNm && along > lineupNm && along <= length+runwayEndNm {
			return typ, true
		}
	}
	return "", false
}
