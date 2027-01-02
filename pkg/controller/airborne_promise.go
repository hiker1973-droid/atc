package controller

import (
	"regexp"
	"strings"
	"time"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/state"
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
// Tacview shows it on the ground; rolling when it is already well down the
// runway. Caller holds c.mu.
func (c *ATCController) departingOnGround(req *ATCRequest) (onGround, rolling bool) {
	lower := strings.ToLower(req.Raw)
	if !strings.Contains(lower, "departing") || containsAny(lower, "clear traffic", "clear of traffic", "airborne", "wheels up", "wheels-up") {
		return false, false
	}
	dep, far, have := c.activeRunwayEnds(c.airfieldState)
	c.allPositionsMu.RLock()
	defer c.allPositionsMu.RUnlock()
	ct := c.lookupContact(req.Callsign)
	if ct == nil || ct.Gone || time.Since(ct.UpdatedAt) > contactFreshFor ||
		ct.AltFt-float64(c.airfieldState.Airfield.ElevationFt) > onGroundAGLFt {
		return false, false
	}
	if have {
		along, off, _ := runwayFrame(dep, far, orb.Point{ct.Lon, ct.Lat})
		rolling = off <= runwayHalfWidthNm && along > lineupNm
	}
	return true, rolling
}

// releaseRepeatFor: an airborne call made twice gets the same words twice, not
// other angels (Ramstein 2027-01-01: angels five, then six).
const releaseRepeatFor = 3 * time.Minute

// departureRelease is the heading and angels for a jet that is airborne.
// Caller holds c.mu.
func (c *ATCController) departureRelease(callsign string, s *state.AirfieldState) string {
	key := compactCallsign(callsign)
	if r, ok := c.releases[key]; ok && time.Since(r.at) < releaseRepeatFor {
		return r.text
	}
	text := c.composer.DepartureReleaseTurn(callsign, s.Airfield.DepartureDistNm, c.playerDepartureHeading(callsign), s.ActiveRunway)
	if c.releases == nil {
		c.releases = map[string]sentText{}
	}
	c.releases[key] = sentText{text, time.Now()}
	return text
}

type sentText struct {
	text string
	at   time.Time
}

// bareAckFor: "Bodo Tower, 302." this soon after the tower spoke to 302 is his
// answer, not a call (said after the taxi and handoff calls on 2027-01-01).
const bareAckFor = 30 * time.Second

var ackFillRe = regexp.MustCompile(`\b(?:tower|ground|departure|traffic|roger|copy|copies|thanks|thank you)\b`)

// isBareAck: the call is no more than the station and a callsign.
func (c *ATCController) isBareAck(req *ATCRequest) bool {
	num := digits(compactCallsign(req.Callsign))
	num = strings.TrimLeft(num, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")
	if num == "" {
		return false
	}
	left := strings.ToLower(req.Raw)
	field := strings.Fields(strings.ToLower(c.composer.TowerCallsign()))
	for _, w := range append(field, strings.Fields(strings.ToLower(req.Callsign))...) {
		left = strings.ReplaceAll(left, w, " ")
	}
	left = ackFillRe.ReplaceAllString(left, " ")
	left = strings.ReplaceAll(digits(left), num, " ")
	if strings.Trim(left, " .,!?-") != "" {
		return false
	}
	c.lastTxMu.Lock()
	defer c.lastTxMu.Unlock()
	for cs, tx := range c.lastTx {
		if time.Since(tx.at) <= bareAckFor && strings.HasSuffix(compactCallsign(cs), num) {
			return true
		}
	}
	return false
}
