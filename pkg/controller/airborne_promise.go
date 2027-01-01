package controller

import (
	"regexp"
	"strings"
	"time"
)

// The heading belongs to the airborne call. Bodo 2027-01-01 13:04:00, still on
// the runway: "Raider 302, departing runway 25, will report airborne" was taken
// for it, and the same heading was given again half a minute later.

// airbornePromiseRe is "will report airborne", or the tower's "report airborne
// when clear" read back. "Reporting airborne" is the call itself.
var airbornePromiseRe = regexp.MustCompile(`\b(?:(?:i|we)[\s']*ll\s+|will\s+|wilco,?\s+)?(?:report|call|advise)\s+(?:you\s+|back\s+)?(?:when\s+|once\s+)?(?:we're\s+|i'm\s+)?airborne(?:\s+(?:and|when|once)\s+clear(?:\s+of\s+(?:the\s+)?(?:active|runway))?)?`)

func stripAirbornePromise(lower string) (string, bool) {
	out := airbornePromiseRe.ReplaceAllString(lower, " ")
	return out, out != lower
}

// departingOnGround: the call says "departing", not that the jet is up, and
// Tacview shows it on the ground. Caller holds c.mu.
func (c *ATCController) departingOnGround(req *ATCRequest) bool {
	lower := strings.ToLower(req.Raw)
	if !strings.Contains(lower, "departing") || containsAny(lower, "clear traffic", "clear of traffic", "airborne", "wheels up", "wheels-up") {
		return false
	}
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	ct := c.lookupContact(req.Callsign)
	return ct != nil && !ct.Gone && time.Since(ct.UpdatedAt) <= contactFreshFor &&
		ct.AltFt-float64(c.airfieldState.Airfield.ElevationFt) <= onGroundAGLFt
}
