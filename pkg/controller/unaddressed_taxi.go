package controller

import (
	"regexp"
	"strings"
	"time"

	"github.com/paulmach/orb"
)

// shortTaxiRe is a whole call asking for taxi and nothing else, the caller's
// own callsign already removed. Anything else in it, another station's name
// say, and it is not ours to answer.
var shortTaxiRe = regexp.MustCompile(`^(?:request(?:ing)?|ready(?: to| for)?)(?: to)? taxi(?: (?:clearance|instructions|to (?:the )?(?:runway|active|parking|ramp)|back|for (?:takeoff|departure)))*(?: runway)?(?: \d{1,2})?(?: (?:left|right|center))?$`)

var notWordRe = regexp.MustCompile(`[^a-z0-9]+`)

// UnaddressedTaxi takes a taxi request without the tower's name, and perhaps
// without a callsign ("Request taxi.", Ramstein 2026-12-31 13:00:14, ignored).
// The radio must be one this tower knows: it has talked to us, or its SRS name
// (srsCallsign, "Raider 302") is a callsign. Tacview, when it has the jet, must
// show it on the ground at this field. nil otherwise.
func (c *ATCController) UnaddressedTaxi(text, towerCallsign, origin, srsCallsign string) *ATCRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	callsign := strings.TrimSpace(srsCallsign)
	seen, known := c.originCallsigns[origin]
	known = known && origin != "" && time.Since(seen.at) < originMemory
	if known {
		callsign = seen.callsign
	}
	if callsign == "" {
		return nil
	}
	said := strings.TrimSpace(notWordRe.ReplaceAllString(strings.ToLower(text), " "))
	word, num, _ := strings.Cut(strings.ToLower(callsign), " ")
	said = strings.TrimSpace(strings.TrimPrefix(said, word+" "))
	if rest, ok := strings.CutPrefix(said, num+" "); ok && num != "" {
		said = rest
	}
	if !shortTaxiRe.MatchString(said) {
		return nil
	}
	c.allPositionsMu.RLock()
	ct := c.lookupContact(callsign)
	here := known // no Tacview: only a radio we have already talked to
	if ct != nil && !ct.Gone {
		af := c.airfieldState.Airfield
		here = ct.AltFt-float64(af.ElevationFt) <= onGroundAGLFt && haversineNm(orb.Point{ct.Lon, ct.Lat}, af.Center) <= aiFieldNm
	}
	c.allPositionsMu.RUnlock()
	if !here {
		return nil
	}
	req := ParseIntent(towerCallsign+", "+callsign+", "+said, towerCallsign)
	if req == nil || req.Type != RequestTaxiClear {
		return nil
	}
	req.Callsign, req.Raw, req.Origin = callsign, text, origin
	return req
}
