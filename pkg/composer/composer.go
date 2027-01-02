// Package composer generates ATC phraseology responses.
// All output follows ICAO phraseology standards with DCS/NATO military adaptations.
// Each response type has 3 unique variations selected randomly for realism.
package composer

import (
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"strings"
)

// ATCComposer generates ATC clearance text for a specific tower callsign.
type ATCComposer struct {
	towerCallsign string
	// expectHandoff: the tower calls departures itself at the departure
	// distance (controller SetDepartureCalls), so the release says "expect
	// handoff" instead of asking the pilot to report.
	expectHandoff bool
}

// SetExpectHandoff switches DepartureRelease between "report seven DME" (the
// pilot calls) and "expect handoff at seven DME" (the tower calls).
func (c *ATCComposer) SetExpectHandoff(on bool) { c.expectHandoff = on }

// NewATCComposer creates a composer for the given tower callsign.
func NewATCComposer(towerCallsign string) *ATCComposer {
	return &ATCComposer{towerCallsign: towerCallsign}
}

// pick selects one string from a slice at random.
func pick(opts []string) string {
	return opts[rand.Intn(len(opts))]
}

// StartupApproval approves engine start — 3 variations. Uses Ground callsign
// (derived from tower) since startup is conventionally a ground-control task.
func (c *ATCComposer) StartupApproval(callsign string, altimeterInHg float64) string {
	ground := strings.Replace(c.towerCallsign, "Tower", "Ground", 1)
	alt := formatAltimeter(altimeterInHg)
	return pick([]string{
		fmt.Sprintf("%s, %s, startup approved.", callsign, ground),
		fmt.Sprintf("%s, %s, startup approved, altimeter %s, advise ready to taxi.", callsign, ground, alt),
		fmt.Sprintf("%s, %s, startup at your discretion, advise when ready to taxi.", callsign, ground),
	})
}

// Squawk assigns a Mode 3 code, digit by digit: "Squawk one five zero seven."
func (c *ATCComposer) Squawk(code string) string {
	words := map[rune]string{'0': "zero", '1': "one", '2': "two", '3': "three", '4': "four", '5': "five", '6': "six", '7': "seven"}
	var out []string
	for _, d := range code {
		if w, ok := words[d]; ok {
			out = append(out, w)
		}
	}
	return "Squawk " + strings.Join(out, " ") + "."
}

// RadioCheck responds to a radio check — 3 variations.
func (c *ATCComposer) RadioCheck(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, loud and clear.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, five by five, go ahead.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, reading you loud and clear.", callsign, c.towerCallsign),
	})
}

// SayAgainNothingOnFile answers a pilot's "say again" when the tower has no
// recent transmission to that callsign to repeat — 3 variations.
func (c *ATCComposer) SayAgainNothingOnFile(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, no recent transmission for you, go ahead.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, negative transmission for you, say request.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, nothing on file for you, go ahead.", callsign, c.towerCallsign),
	})
}

// WindCheck answers "wind check" / "say altimeter" — 3 variations.
func (c *ATCComposer) WindCheck(callsign, activeRunway string, windFromMag, windKts, altimeterInHg float64) string {
	rwy := spellRunway(activeRunway)
	wind := formatWind(windFromMag, windKts)
	alt := formatAltimeter(altimeterInHg)
	return pick([]string{
		fmt.Sprintf("%s, %s, wind %s, altimeter %s.", callsign, c.towerCallsign, wind, alt),
		fmt.Sprintf("%s, %s, wind %s, altimeter %s, runway %s in use.", callsign, c.towerCallsign, wind, alt, rwy),
		fmt.Sprintf("%s, %s, runway %s, wind %s, altimeter %s.", callsign, c.towerCallsign, rwy, wind, alt),
	})
}

// Landing options a pilot can ask for instead of a full stop. OptionNone is a
// normal landing and gets ClearedToLand.
const (
	OptionNone        = ""
	OptionTouchAndGo  = "touch and go"
	OptionLowApproach = "low approach"
	OptionTheOption   = "option"
)

// OptionClearance clears a touch and go, low approach or the option in place
// of "cleared to land" — 3 variations. wheelsCheck behaves as in ClearedToLand.
func (c *ATCComposer) OptionClearance(callsign, activeRunway string, windFromMag, windKts float64, option string, wheelsCheck bool) string {
	rwy := spellRunway(activeRunway)
	wind := formatWind(windFromMag, windKts)
	gear := ""
	if wheelsCheck {
		gear = " check wheels down,"
	}
	clearance := "cleared for the option"
	switch option {
	case OptionTouchAndGo:
		clearance = "cleared touch and go"
	case OptionLowApproach:
		clearance = "cleared low approach"
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, runway %s, wind %s,%s %s.", callsign, c.towerCallsign, rwy, wind, gear, clearance),
		fmt.Sprintf("%s, %s, wind %s, runway %s,%s %s.", callsign, c.towerCallsign, wind, rwy, gear, clearance),
		fmt.Sprintf("%s, runway %s, wind %s,%s %s.", callsign, rwy, wind, gear, clearance),
	})
}

// HungOrdnanceAck handles a hung-ordnance recovery: straight in (no overhead
// break over the field with a live store), then a dearm stop at the end of
// the runway — 3 variations.
func (c *ATCComposer) HungOrdnanceAck(callsign, activeRunway string, windFromMag, windKts, altimeterInHg float64) string {
	rwy := spellRunway(activeRunway)
	wind := formatWind(windFromMag, windKts)
	alt := formatAltimeter(altimeterInHg)
	return pick([]string{
		fmt.Sprintf("%s, %s, copy hung ordnance, fly straight in runway %s, avoid overflight of the field, wind %s, altimeter %s, hold at the end of the runway for dearm.", callsign, c.towerCallsign, rwy, wind, alt),
		fmt.Sprintf("%s, %s, roger hung ordnance, straight in runway %s, no overhead, wind %s, altimeter %s, report five mile final, expect dearm after landing.", callsign, c.towerCallsign, rwy, wind, alt),
		fmt.Sprintf("%s, %s, copy hung ordnance, straight in approach runway %s, wind %s, altimeter %s, stop at the end of the runway, dearm crew is standing by.", callsign, c.towerCallsign, rwy, wind, alt),
	})
}

// CardinalWord returns "north", "northeast", ... for a 0–360 bearing. One word
// with no hyphen, so TTS doesn't read a pause into it.
func CardinalWord(deg float64) string {
	n := int(math.Mod(deg+22.5+360, 360)/45) % 8
	return []string{"north", "northeast", "east", "southeast", "south", "southwest", "west", "northwest"}[n]
}

// UnknownTrafficSayIntentions calls an aircraft that has come into the zone
// without talking to the tower. fromFieldDeg is the true bearing from the
// field to the aircraft, so "six miles northeast" is where they are — 3 variations.
func (c *ATCComposer) UnknownTrafficSayIntentions(callsign string, distNm int, fromFieldDeg float64) string {
	where := fmt.Sprintf("%s %s", milesToWord(distNm), CardinalWord(fromFieldDeg))
	return pick([]string{
		fmt.Sprintf("%s, %s, %s of the field, say intentions.", callsign, c.towerCallsign, where),
		fmt.Sprintf("%s, %s, radar contact %s, say intentions.", callsign, c.towerCallsign, where),
		fmt.Sprintf("%s, %s, you are %s and entering my airspace, say intentions.", callsign, c.towerCallsign, where),
	})
}

// ReportClearOfRunway chases a landed aircraft that has slowed to taxi speed
// without calling runway vacated — 3 variations.
func (c *ATCComposer) ReportClearOfRunway(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, report clear of the runway.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, say position, report runway vacated.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, verify clear of the runway.", callsign, c.towerCallsign),
	})
}

// TaxiClearance issues taxi instructions — 3 variations.
//
// speaker is who says it ("Senaki Ground"; "" = the tower) and via the route
// ("November to Alpha"; "" = none).
func (c *ATCComposer) TaxiClearance(callsign, speaker, activeRunway string, altimeterInHg float64, via string) string {
	if speaker == "" {
		speaker = c.towerCallsign
	}
	alt := formatAltimeter(altimeterInHg)
	rwy := spellRunway(activeRunway)
	route := parkingRoute(via)
	return pick([]string{
		fmt.Sprintf("%s, %s, taxi to runway %s%s, altimeter %s, hold short, advise ready.", callsign, speaker, rwy, route, alt),
		fmt.Sprintf("%s, %s, altimeter %s, cleared to taxi runway %s%s, hold short and call ready.", callsign, speaker, alt, rwy, route),
		fmt.Sprintf("%s, %s, roger, altimeter %s, taxi runway %s%s, hold short of the runway, advise when ready for takeoff.", callsign, speaker, alt, rwy, route),
	})
}

// HoldShort tells a pilot to hold short — 3 variations.
func (c *ATCComposer) HoldShort(callsign, activeRunway string) string {
	rwy := spellRunway(activeRunway)
	return pick([]string{
		fmt.Sprintf("%s, %s, hold short runway %s, number one, advise ready.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, hold short of runway %s, standby.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, hold your position short of runway %s, you are next for departure.", callsign, c.towerCallsign, rwy),
	})
}

// HoldShortTraffic holds departure due to inbound — 3 variations.
func (c *ATCComposer) HoldShortTraffic(callsign, activeRunway, trafficCallsign string, trafficDistNm float64) string {
	rwy := spellRunway(activeRunway)
	dist := int(math.Round(trafficDistNm))
	return pick([]string{
		fmt.Sprintf("%s, %s, hold short runway %s, %s is %d miles on final.", callsign, c.towerCallsign, rwy, trafficCallsign, dist),
		fmt.Sprintf("%s, %s, hold position runway %s, traffic on %d mile final.", callsign, c.towerCallsign, rwy, dist),
		fmt.Sprintf("%s, %s, hold short, %d mile final traffic, %s, will advise.", callsign, c.towerCallsign, dist, trafficCallsign),
	})
}

// HoldShortLineUpAndWait acks a holding-short call with no traffic on final —
// TX1 of the two-stage auto-release flow. The controller fires ClearedForTakeoff
// as TX2 15-20 s later (autoReleaseDelay). Three variants. (For the with-traffic LUAW
// variant see LineUpAndWait.)
func (c *ATCComposer) HoldShortLineUpAndWait(callsign, activeRunway string) string {
	rwy := spellRunway(activeRunway)
	return pick([]string{
		fmt.Sprintf("%s, %s, runway %s, line up and wait.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, line up and wait runway %s.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, runway %s line up and wait, will advise.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, runway %s, line up and wait, hold for release.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, taxi up to runway %s, line up and wait.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, line up and wait runway %s, standby for takeoff.", callsign, c.towerCallsign, rwy),
	})
}

// LineUpAndWait enters aircraft onto runway without takeoff clearance — 3 variations.
func (c *ATCComposer) LineUpAndWait(callsign, activeRunway, trafficCallsign string, trafficDistNm float64) string {
	rwy := spellRunway(activeRunway)
	dist := int(math.Round(trafficDistNm))
	return pick([]string{
		fmt.Sprintf("%s, %s, runway %s, line up and wait, %s is %d miles final.", callsign, c.towerCallsign, rwy, trafficCallsign, dist),
		fmt.Sprintf("%s, %s, line up and wait runway %s, traffic %d miles on final.", callsign, c.towerCallsign, rwy, dist),
		fmt.Sprintf("%s, %s, pull forward, runway %s, line up and wait, %d mile final %s.", callsign, c.towerCallsign, rwy, dist, trafficCallsign),
	})
}

// ClearedForTakeoff issues takeoff clearance — 4 variations.
// position is the aircraft's slot in the active-departure queue (1 = first).
func (c *ATCComposer) ClearedForTakeoff(callsign, activeRunway string, windFromMag, windKts float64, trafficOnFinal, position int) string {
	rwy := spellRunway(activeRunway)
	wind := formatWind(windFromMag, windKts)
	trafficNote := ""
	if trafficOnFinal > 0 {
		trafficNote = fmt.Sprintf(", traffic on final")
	}
	if position < 1 {
		position = 1
	}
	pos := numberWord(position)
	return pick([]string{
		fmt.Sprintf("%s, %s, wind %s, runway %s%s, cleared for takeoff. Report airborne when clear.", callsign, c.towerCallsign, wind, rwy, trafficNote),
		fmt.Sprintf("%s, %s, runway %s, wind %s%s, you are cleared for takeoff. Report airborne when clear.", callsign, c.towerCallsign, rwy, wind, trafficNote),
		fmt.Sprintf("%s, %s, cleared for takeoff runway %s, wind %s%s, report airborne when clear, have a good flight.", callsign, c.towerCallsign, rwy, wind, trafficNote),
		fmt.Sprintf("%s, %s, number %s, runway %s, wind %s%s, cleared for takeoff. Report airborne when clear.", callsign, c.towerCallsign, pos, rwy, wind, trafficNote),
		fmt.Sprintf("%s, %s, runway %s, wind %s%s, cleared for takeoff, report airborne.", callsign, c.towerCallsign, rwy, wind, trafficNote),
		fmt.Sprintf("%s, %s, wind %s, cleared for takeoff runway %s%s, report airborne when clear.", callsign, c.towerCallsign, wind, rwy, trafficNote),
		fmt.Sprintf("%s, %s, clear for departure runway %s, wind %s%s, report airborne when clear.", callsign, c.towerCallsign, rwy, wind, trafficNote),
		fmt.Sprintf("%s, %s, winds %s, runway %s%s, you're cleared for takeoff, good hunting, report airborne.", callsign, c.towerCallsign, wind, rwy, trafficNote),
		fmt.Sprintf("%s, %s, runway %s, wind %s%s, cleared for departure, report airborne when clear.", callsign, c.towerCallsign, rwy, wind, trafficNote),
		fmt.Sprintf("%s, %s, wind %s, you are cleared for departure runway %s%s, report airborne.", callsign, c.towerCallsign, wind, rwy, trafficNote),
	})
}

// SpokenWake is the wake turbulence caution behind a heavy of type typ.
func SpokenWake(typ string) string {
	if typ == "" {
		return "caution wake turbulence, heavy ahead"
	}
	return "caution wake turbulence, heavy " + typ + " ahead"
}

// TowerCallsign is the name this tower speaks under.
func (c *ATCComposer) TowerCallsign() string { return c.towerCallsign }

// InsertCaution puts a caution early in a transmission to callsign, so that the
// clearance stays the last thing heard.
func (c *ATCComposer) InsertCaution(callsign, text, caution string) string {
	if caution == "" {
		return text
	}
	for _, head := range []string{callsign + ", " + c.towerCallsign + ", ", callsign + ", "} {
		if rest, ok := strings.CutPrefix(text, head); ok {
			return head + caution + ", " + rest
		}
	}
	return text
}

// DepartureRelease confirms post-takeoff departure — 3 variations.
// The angels arg is ignored; we randomize 3–6 per call so successive
// departures don't all get assigned the same altitude. Range chosen
// to stay below typical MOA/CAS floors at the UAE training fields —
// angels 7 was too high in live ops. Pilot is told to call tower
// back at distNm DME for the Command handoff - or, when the tower makes that
// call itself, to expect it there (operator 2026-10-15: "change it to expect
// handoff at seven").
func (c *ATCComposer) DepartureRelease(callsign string, distNm, angels int) string {
	dist := numberWord(distNm)
	ang := numberWord(3 + rand.Intn(4))
	if c.expectHandoff {
		return pick([]string{
			fmt.Sprintf("%s, %s, proceed to angels %s, expect handoff at %s DME.", callsign, c.towerCallsign, ang, dist),
			fmt.Sprintf("%s, %s, climb angels %s, expect handoff at %s DME.", callsign, c.towerCallsign, ang, dist),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, proceed to angels %s, report %s DME.", callsign, c.towerCallsign, ang, dist),
		fmt.Sprintf("%s, %s, proceed to angels %s, report passing %s DME.", callsign, c.towerCallsign, ang, dist),
		fmt.Sprintf("%s, %s, proceed to angels %s, frequency change approved at %s DME.", callsign, c.towerCallsign, ang, dist),
	})
}

// DepartureReleaseTurn is DepartureRelease with a heading, magnetic; 0 for none
// (operator 2027-01-01: "turn heading xxx to angels xxx, 7 miles"). The jet is
// pointed somewhere, so nothing under angels 5: Bodo has 4,000 ft hills inland.
func (c *ATCComposer) DepartureReleaseTurn(callsign string, distNm, heading int, runway string) string {
	turn := SpokenTurn(heading, runway)
	if turn == "" {
		return c.DepartureRelease(callsign, distNm, 0)
	}
	then := "expect handoff at"
	if !c.expectHandoff {
		then = "report"
	}
	return fmt.Sprintf("%s, %s, %s, %s angels %s, %s %s miles.", callsign, c.towerCallsign, turn,
		pick([]string{"climb to", "proceed to"}), numberWord(5+rand.Intn(2)), then, numberWord(distNm))
}

// SpokenTurn is "turn heading zero six zero", or "fly runway heading" when that
// is about where it goes; "" for heading 0.
func SpokenTurn(heading int, runway string) string {
	if heading <= 0 {
		return ""
	}
	if rwy, err := strconv.Atoi(strings.TrimRight(runway, "LRC")); err == nil {
		if off := (heading - rwy*10 + 540) % 360; off >= 170 && off <= 190 {
			return "fly runway heading"
		}
	}
	return "turn heading " + spellNumberDigits(heading, 3)
}

// VerifyHoldShortPosition asks the pilot to confirm their position when
// Tacview shows them too far from the runway threshold to be holding short.
// Used by the --position-check gate. Three variants.
func (c *ATCComposer) VerifyHoldShortPosition(callsign, runway string) string {
	rwy := spellRunway(runway)
	return pick([]string{
		fmt.Sprintf("%s, %s, unable to confirm hold-short position runway %s, say position.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, your position does not appear to be at the hold short of runway %s, verify and report.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, do not see you at the hold short, runway %s, confirm position.", callsign, c.towerCallsign, rwy),
	})
}

// QueuePositionSuffix returns a short sentence to append to a hold response
// when an aircraft is at position 2 or 3 in the departure queue. Capped at
// position 3 (handler-side); positions 4+ get nothing since they'll hear the
// ones ahead of them get cleared first. Three variants.
func (c *ATCComposer) QueuePositionSuffix(position int, aheadCallsign string) string {
	pos := numberWord(position)
	return pick([]string{
		fmt.Sprintf(" You're number %s for departure behind %s.", pos, aheadCallsign),
		fmt.Sprintf(" Number %s in sequence behind %s.", pos, aheadCallsign),
		fmt.Sprintf(" Sequence number %s, behind %s.", pos, aheadCallsign),
	})
}

// HoldShortForLine holds a departure behind traffic on the runway or ahead in
// the line, and gives its number. traffic is the spoken traffic: "flight of
// three A-10s, Hawg two two, ahead of you".
func (c *ATCComposer) HoldShortForLine(callsign, runway string, number int, traffic string) string {
	rwy := spellRunway(runway)
	pos := numberWord(number)
	return pick([]string{
		fmt.Sprintf("%s, %s, hold short runway %s, number %s for takeoff, %s.", callsign, c.towerCallsign, rwy, pos, traffic),
		fmt.Sprintf("%s, %s, hold short of runway %s, you are number %s for departure, %s.", callsign, c.towerCallsign, rwy, pos, traffic),
		fmt.Sprintf("%s, %s, number %s for takeoff, %s, hold short runway %s.", callsign, c.towerCallsign, pos, traffic, rwy),
	})
}

// HoldForSpacing tells a pilot to hold short because the previous departure
// was cleared too recently — used by the controller's departure-spacing gate
// (DepartureSpacingSec). Three variants. secondsLeft is the remaining cooldown
// in whole seconds.
func (c *ATCComposer) HoldForSpacing(callsign, runway string, secondsLeft int) string {
	rwy := spellRunway(runway)
	secs := numberWord(secondsLeft)
	return pick([]string{
		fmt.Sprintf("%s, %s, hold short runway %s, departure spacing in %s seconds.", callsign, c.towerCallsign, rwy, secs),
		fmt.Sprintf("%s, %s, hold short %s, traffic spacing, will advise in %s seconds.", callsign, c.towerCallsign, rwy, secs),
		fmt.Sprintf("%s, %s, hold short, departure spacing %s seconds.", callsign, c.towerCallsign, secs),
	})
}

// HandoffToCommand issues frequency change to command net — 3 variations.
func (c *ATCComposer) HandoffToCommand(callsign, handoffCallsign string, freqMHz float64, preset string) string {
	freq := spellFrequency(freqMHz)
	if preset == "" {
		// Mozdok: red's Command sits on a different button in each jet.
		return pick([]string{
			fmt.Sprintf("%s, %s, contact %s, %s. Good day.", callsign, c.towerCallsign, handoffCallsign, freq),
			fmt.Sprintf("%s, %s, switch to %s, %s. Safe skies.", callsign, c.towerCallsign, handoffCallsign, freq),
			fmt.Sprintf("%s, %s, frequency change approved, %s on %s.", callsign, c.towerCallsign, handoffCallsign, freq),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, contact %s, %s, %s. Good day.", callsign, c.towerCallsign, handoffCallsign, freq, preset),
		fmt.Sprintf("%s, %s, switch to %s, %s, %s. Safe skies.", callsign, c.towerCallsign, handoffCallsign, freq, preset),
		fmt.Sprintf("%s, %s, frequency change approved, %s on %s, %s.", callsign, c.towerCallsign, handoffCallsign, freq, preset),
	})
}

// departureName is the tower's departure position: "Senaki Tower" -> "Senaki
// Departure".
func (c *ATCComposer) departureName() string {
	if base, ok := strings.CutSuffix(c.towerCallsign, " Tower"); ok {
		return base + " Departure"
	}
	return c.towerCallsign + " Departure"
}

// DepartureLeavingAirspace is the tower's own call when a departure passes
// the departure distance (operator 2026-10-15): it replaces the pilot's
// "seven DME" report. angels is the Tacview altitude in thousands; signOff
// is the field's farewell ("G'day"), "" for "Good day".
func (c *ATCComposer) DepartureLeavingAirspace(callsign string, distNm, angels int, handoffCallsign string, freqMHz float64, preset, signOff string) string {
	if signOff == "" {
		signOff = "Good day"
	}
	dep := c.departureName()
	dist, ang := numberWord(distNm), numberWord(angels)
	if handoffCallsign == "" || freqMHz <= 0 {
		return fmt.Sprintf("%s, %s, %s miles, angels %s, leaving my airspace, frequency change approved. %s.", callsign, dep, dist, ang, signOff)
	}
	dest := fmt.Sprintf("%s, %s", handoffCallsign, spellFrequency(freqMHz))
	if preset != "" {
		dest += ", " + preset
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, %s miles, angels %s, leaving my airspace. Contact %s. %s.", callsign, dep, dist, ang, dest, signOff),
		fmt.Sprintf("%s, %s, have you %s miles, angels %s, you are leaving my airspace. Push %s. %s.", callsign, dep, dist, ang, dest, signOff),
		fmt.Sprintf("%s, %s, %s miles out, angels %s, leaving the zone. Contact %s. %s.", callsign, dep, dist, ang, dest, signOff),
	})
}

// DepartureCopy answers a pilot's "seven DME" call after the tower has already
// handed the flight off.
func (c *ATCComposer) DepartureCopy(callsign string) string {
	return fmt.Sprintf("%s, %s, copy.", callsign, c.departureName())
}

// Handoff is the generic radio-communications transfer used by every role.
// FAA JO 7110.65 2-1-17 phraseology is "CONTACT (facility name or location name
// and terminal function), (frequency)" — the receiving facility is named first
// and the frequency last, so the pilot hears the number immediately before
// switching. The trailing courtesy and the optional preset are the DCS/SRS
// adaptation (pilots tune presets, not raw frequencies).
//
// toName is the receiving controller ("Marshal", "vSFG-7-Command", "Al Minhad
// Tower"); preset may be empty when the destination has no assigned channel.
// 3 variations.
func (c *ATCComposer) Handoff(callsign, toName string, freqMHz float64, preset, courtesy string) string {
	dest := toName
	if freqMHz > 0 {
		dest = fmt.Sprintf("%s, %s", toName, spellFrequency(freqMHz))
	}
	if preset != "" {
		dest = fmt.Sprintf("%s, %s", dest, preset)
	}
	if courtesy != "" {
		courtesy = " " + courtesy
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, contact %s.%s", callsign, c.towerCallsign, dest, courtesy),
		fmt.Sprintf("%s, %s, switch to %s.%s", callsign, c.towerCallsign, dest, courtesy),
		fmt.Sprintf("%s, %s, frequency change approved, contact %s.%s", callsign, c.towerCallsign, dest, courtesy),
	})
}

// HandoffAck answers a pilot-initiated "pushing <controller>" courtesy call.
// Short ack only — the frequency was already issued in the Handoff TX, so
// repeating it just burns radio time. 3 variations.
func (c *ATCComposer) HandoffAck(callsign, toName string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, cleared handoff to %s, good day.", callsign, c.towerCallsign, toName),
		fmt.Sprintf("%s, %s, roger pushing %s, good day.", callsign, c.towerCallsign, toName),
		fmt.Sprintf("%s, %s, copy switch to %s, good day.", callsign, c.towerCallsign, toName),
	})
}

// PushingCommandAck answers a pilot-initiated "pushing command" call — short
// courtesy clearance, no need to re-issue freq/preset since the pilot is
// already switching. 3 variations.
func (c *ATCComposer) PushingCommandAck(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, cleared handoff to command, good day.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, roger pushing command, good day.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, copy switch to command, good day.", callsign, c.towerCallsign),
	})
}

// DistanceInitialAck removed — no controller path called it. The ≤15 NM
// distance-initial call is served by sequencedArrivalResponse, which routes to
// InboundAck or SequencedInitialAck.


// OverheadAck sequences a pilot overhead — 3 variations.
func (c *ATCComposer) OverheadAck(callsign, activeRunway, breakDirection string, trafficAhead int) string {
	rwy := spellRunway(activeRunway)
	seq := numberWord(trafficAhead + 1)
	brk := breakDirection
	if brk != "left" && brk != "right" {
		brk = "left"
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, approved %s break runway %s, number %s, report base, final.", callsign, c.towerCallsign, brk, rwy, seq),
		fmt.Sprintf("%s, %s, number %s, runway %s, %s break approved, report base, final.", callsign, c.towerCallsign, seq, rwy, brk),
		fmt.Sprintf("%s, %s, roger initial, %s break approved runway %s, number %s, report base, final.", callsign, c.towerCallsign, brk, rwy, seq),
	})
}

// OverheadBreakAck acknowledges pilot overhead for VFR break — 3 variations.
func (c *ATCComposer) OverheadBreakAck(callsign, activeRunway string, trafficAhead int) string {
	seq := numberWord(trafficAhead + 1)
	if trafficAhead == 0 {
		return pick([]string{
			fmt.Sprintf("%s, %s, number %s, report break.", callsign, c.towerCallsign, seq),
			fmt.Sprintf("%s, %s, you are number %s, break when ready, report break.", callsign, c.towerCallsign, seq),
			fmt.Sprintf("%s, %s, cleared break runway %s, report break.", callsign, c.towerCallsign, spellRunway(activeRunway)),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, number %s, follow traffic in the break, report break.", callsign, c.towerCallsign, seq),
		fmt.Sprintf("%s, %s, number %s, traffic in the break ahead of you, report break.", callsign, c.towerCallsign, seq),
		fmt.Sprintf("%s, %s, you are number %s, follow the break, report when you break.", callsign, c.towerCallsign, seq),
	})
}

// BreakAck acknowledges the overhead break — 3 variations.
func (c *ATCComposer) BreakAck(callsign, activeRunway string, trafficAhead int) string {
	rwy := spellRunway(activeRunway)
	seq := numberWord(trafficAhead + 1)
	if trafficAhead == 0 {
		return pick([]string{
			fmt.Sprintf("%s, %s, number %s, report downwind.", callsign, c.towerCallsign, seq),
			fmt.Sprintf("%s, %s, roger break, number %s, report downwind.", callsign, c.towerCallsign, seq),
			fmt.Sprintf("%s, %s, break acknowledged, report downwind runway %s.", callsign, c.towerCallsign, rwy),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, number %s for runway %s, report downwind.", callsign, c.towerCallsign, seq, rwy),
		fmt.Sprintf("%s, %s, roger, number %s, follow traffic, report downwind.", callsign, c.towerCallsign, seq),
		fmt.Sprintf("%s, %s, break acknowledged, you are number %s, report downwind.", callsign, c.towerCallsign, seq),
	})
}

// DownwindAck acknowledges downwind call — 3 variations.
func (c *ATCComposer) DownwindAck(callsign, activeRunway string, trafficAhead int) string {
	seq := numberWord(trafficAhead + 1)
	return pick([]string{
		fmt.Sprintf("%s, %s, number %s, report base.", callsign, c.towerCallsign, seq),
		fmt.Sprintf("%s, number %s, report base.", callsign, seq),
		fmt.Sprintf("%s, %s, number %s, call base.", callsign, c.towerCallsign, seq),
	})
}

// ExtendDownwind extends downwind for spacing — 3 variations.
func (c *ATCComposer) ExtendDownwind(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, extend downwind, maintain altitude, I'll call your base.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, hold your downwind, traffic ahead on final, stand by for base.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, continue downwind and hold altitude, spacing with traffic ahead, I'll call your base.", callsign, c.towerCallsign),
	})
}

// BaseAck acknowledges base call — 3 variations.
//
// The base leg is where a military tower issues the wheels-down check, so
// wheelsCheck normally fires here and the caller suppresses the later
// ClearedToLand copy. Suppressed only when the pilot already reported gear down.
func (c *ATCComposer) BaseAck(callsign, activeRunway string, seqNum int, wheelsCheck bool) string {
	// Extract modex from callsign (last word, e.g. "Raider 032" → "032")
	modex := callsign
	if parts := strings.Fields(callsign); len(parts) > 1 {
		modex = parts[len(parts)-1]
	}
	if wheelsCheck {
		return pick([]string{
			fmt.Sprintf("%s, affirmative, check wheels down.", modex),
			fmt.Sprintf("%s, %s, affirmative, check wheels down.", modex, c.towerCallsign),
			fmt.Sprintf("Affirmative, %s, check wheels down.", modex),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, affirmative.", modex),
		fmt.Sprintf("%s, %s, affirmative.", modex, c.towerCallsign),
		fmt.Sprintf("Affirmative, %s.", modex),
	})
}

// ClearedToLand issues landing clearance — 3 variations.
//
// Element order follows FAA JO 7110.65 3-10-5: RUNWAY (number), WIND (direction
// and velocity), CLEARED TO LAND. The runway always precedes the clearance so
// the clearance itself is the last thing the pilot hears.
//
// wheelsCheck inserts the mandatory military wheels-down check. Controllers at
// USA/USAF/USN fields issue it on every approach — day and night — unless the
// pilot has already reported gear down, which is what the caller uses to
// suppress it.
func (c *ATCComposer) ClearedToLand(callsign, activeRunway string, windFromMag, windKts float64, wheelsCheck bool) string {
	rwy := spellRunway(activeRunway)
	wind := formatWind(windFromMag, windKts)
	gear := ""
	if wheelsCheck {
		gear = " check wheels down,"
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, runway %s, wind %s,%s cleared to land.", callsign, c.towerCallsign, rwy, wind, gear),
		fmt.Sprintf("%s, %s, wind %s, runway %s,%s cleared to land.", callsign, c.towerCallsign, wind, rwy, gear),
		fmt.Sprintf("%s, runway %s, wind %s,%s cleared to land.", callsign, rwy, wind, gear),
	})
}

// ContinueInbound responds to a far-out inbound call ("30 miles inbound")
// with an expect-runway + report-point reply instead of immediate field info.
// 3 variations. Report point is set to roughly half the current distance so
// the next call lands well inside the pattern.
func (c *ATCComposer) ContinueInbound(callsign, activeRunway string, distNm, sequenceNum int) string {
	rwy := spellRunway(activeRunway)
	reportAt := distNm / 2
	if reportAt < 5 {
		reportAt = 5
	}
	reportWord := numberWord(reportAt)
	traffic := ""
	if sequenceNum > 1 {
		traffic = fmt.Sprintf(" Number %s in sequence.", numberWord(sequenceNum))
	}
	// "Call N mile final" only for a real final. Senaki 2026-10-15 19:26 told
	// a jet at 45 miles to "call 22 mile final".
	callAt := fmt.Sprintf("call %s mile final", reportWord)
	if reportAt > 10 {
		callAt = fmt.Sprintf("call %s miles", reportWord)
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, expect runway %s, continue inbound, report %s miles.%s", callsign, c.towerCallsign, rwy, reportWord, traffic),
		fmt.Sprintf("%s, %s, runway %s is active, continue inbound, %s.%s", callsign, c.towerCallsign, rwy, callAt, traffic),
		fmt.Sprintf("%s, %s, copy inbound, plan runway %s, report %s miles.%s", callsign, c.towerCallsign, rwy, reportWord, traffic),
	})
}

// InboundAck acknowledges inbound and provides field info — 3 variations.
// InboundAck answers a VFR inbound/initial call with the field information an
// overhead-maneuver arrival is owed — 3 variations.
//
// FAA JO 7110.65 3-10-12 requires the arrival call to carry pattern altitude and
// direction of traffic, then request a report at initial:
//
//	"Air Force Three Six Eight, Runway Six, wind zero seven zero at eight,
//	 pattern altitude six thousand, report initial."
//
// patternAltFt comes from Airfield.PatternAltFt and breakDirection from
// Airfield.BreakDirections[activeRunway]; both fall back cleanly when unset.
//
// Trimmed 2026-10-15 to cut ElevenLabs credits and air time (operator picked
// "shorten the longest tower replies"): the pattern altitude and direction of
// traffic are on the kneeboard and the break direction comes with the
// overhead clearance, and "No traffic ahead" is only said when there is some.
// The 210-character reply is now about 115. patternAltFt / breakDirection are
// still accepted so the callers need not change; inboundPatternInfo puts the
// pattern elements back.
func (c *ATCComposer) InboundAck(callsign, activeRunway string, windFromMag, windKts, altimeterInHg float64, patternAltFt int, breakDirection string, trafficAhead int) string {
	rwy := spellRunway(activeRunway)
	wind := formatWind(windFromMag, windKts)
	alt := formatAltimeter(altimeterInHg)
	pattern := ""
	if inboundPatternInfo {
		pattern = patternClause(patternAltFt, breakDirection)
	}
	traffic := ""
	switch trafficAhead {
	case 0:
	case 1:
		traffic = "One aircraft ahead of you. "
	default:
		traffic = fmt.Sprintf("%s aircraft ahead of you. ", numberWord(trafficAhead))
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, runway %s, wind %s, altimeter %s%s. %sReport initial.", callsign, c.towerCallsign, rwy, wind, alt, pattern, traffic),
		fmt.Sprintf("%s, %s, altimeter %s, runway %s, wind %s%s. %sReport initial.", callsign, c.towerCallsign, alt, rwy, wind, pattern, traffic),
		fmt.Sprintf("%s, %s, runway %s, altimeter %s, wind %s%s. %sReport initial.", callsign, c.towerCallsign, rwy, alt, wind, pattern, traffic),
	})
}

// inboundPatternInfo puts the 3-10-12 pattern altitude and direction of
// traffic back on the arrival calls (InboundAck, SequencedInitialAck). Off
// since 2026-10-15 - shorter replies, fewer ElevenLabs credits.
var inboundPatternInfo = false

// patternClause renders the 3-10-12 pattern-altitude and direction-of-traffic
// elements as a clause ready to append to a field-information reply, e.g.
// ", pattern altitude one thousand five hundred, left turns". Either element is
// dropped when the airfield config doesn't supply it; returns "" when neither
// is known so callers can concatenate unconditionally.
func patternClause(patternAltFt int, breakDirection string) string {
	var parts []string
	if patternAltFt > 0 {
		parts = append(parts, fmt.Sprintf("pattern altitude %s", spellAltitudeFt(patternAltFt)))
	}
	if breakDirection == "left" || breakDirection == "right" {
		parts = append(parts, fmt.Sprintf("%s turns", breakDirection))
	}
	if len(parts) == 0 {
		return ""
	}
	return ", " + strings.Join(parts, ", ")
}

// HoldForSequence sequences traffic — 3 variations.
func (c *ATCComposer) HoldForSequence(callsign string, sequenceNum int, activeRunway string) string {
	rwy := spellRunway(activeRunway)
	if sequenceNum <= 0 {
		return pick([]string{
			fmt.Sprintf("%s, %s, hold outside the pattern at current altitude, runway %s is busy, stand by for sequence.", callsign, c.towerCallsign, rwy),
			fmt.Sprintf("%s, %s, hold clear of the pattern, maintain altitude, expect a five minute delay.", callsign, c.towerCallsign),
			fmt.Sprintf("%s, %s, unable to sequence at this time, hold outside, runway %s is occupied.", callsign, c.towerCallsign, rwy),
		})
	}
	seq := numberWord(sequenceNum)
	return pick([]string{
		fmt.Sprintf("%s, %s, you are number %s for runway %s, extend downwind and maintain altitude, I'll call your base.", callsign, c.towerCallsign, seq, rwy),
		fmt.Sprintf("%s, %s, number %s for runway %s, hold your downwind, stand by for base call.", callsign, c.towerCallsign, seq, rwy),
		fmt.Sprintf("%s, %s, number %s in sequence, runway %s, extend downwind and hold altitude.", callsign, c.towerCallsign, seq, rwy),
	})
}

// TrafficInSight approves visual separation — 3 variations.
func (c *ATCComposer) TrafficInSight(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, maintain visual separation, report final.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, roger, maintain visual, call final.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, maintain visual separation with traffic, report final.", callsign, c.towerCallsign),
	})
}

// NegativeContact re-issues traffic advisory — 3 variations.
func (c *ATCComposer) NegativeContact(callsign, trafficDescription string) string {
	if trafficDescription == "" {
		return pick([]string{
			fmt.Sprintf("%s, %s, traffic no longer a factor, continue approach.", callsign, c.towerCallsign),
			fmt.Sprintf("%s, %s, disregard traffic, continue approach.", callsign, c.towerCallsign),
			fmt.Sprintf("%s, %s, traffic is no longer a factor, continue.", callsign, c.towerCallsign),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, traffic is %s, continue search, report traffic in sight or final.", callsign, c.towerCallsign, trafficDescription),
		fmt.Sprintf("%s, %s, traffic %s, look again, advise visual contact or call final.", callsign, c.towerCallsign, trafficDescription),
		fmt.Sprintf("%s, %s, unable to confirm traffic contact, %s, continue approach and advise.", callsign, c.towerCallsign, trafficDescription),
	})
}

// GoAround instructs go-around — 3 variations.
func (c *ATCComposer) GoAround(callsign, activeRunway string) string {
	rwy := spellRunway(activeRunway)
	return pick([]string{
		fmt.Sprintf("%s, go around, %s, climb runway heading, report downwind runway %s.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, go around, climb and maintain pattern altitude, report downwind.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, go around immediately, %s, fly runway heading, climb to pattern altitude, report downwind runway %s.", callsign, c.towerCallsign, rwy),
	})
}

// GoAroundConflict proactive go-around due to departure — 3 variations.
func (c *ATCComposer) GoAroundConflict(callsign, activeRunway, departureCallsign string) string {
	rwy := spellRunway(activeRunway)
	return pick([]string{
		fmt.Sprintf("%s, go around, %s, %s is rolling runway %s, climb and maintain pattern altitude, report downwind.", callsign, c.towerCallsign, departureCallsign, rwy),
		fmt.Sprintf("%s, go around immediately, %s, traffic departing runway %s, %s, fly runway heading, report downwind.", callsign, c.towerCallsign, rwy, departureCallsign),
		fmt.Sprintf("%s, %s, go around, %s departing below you runway %s, climb to pattern altitude, report downwind.", callsign, c.towerCallsign, departureCallsign, rwy),
	})
}

// StraightInApproved clears IFR straight-in — 3 variations.
func (c *ATCComposer) StraightInApproved(callsign, activeRunway string, altimeterInHg float64) string {
	rwy := spellRunway(activeRunway)
	alt := formatAltimeter(altimeterInHg)
	return pick([]string{
		fmt.Sprintf("%s, %s, straight-in runway %s approved, altimeter %s, report final.", callsign, c.towerCallsign, rwy, alt),
		fmt.Sprintf("%s, %s, cleared straight-in approach runway %s, altimeter %s, call final.", callsign, c.towerCallsign, rwy, alt),
		fmt.Sprintf("%s, %s, roger, straight-in runway %s, altimeter %s, advise final.", callsign, c.towerCallsign, rwy, alt),
	})
}

// StraightInSequenced approves straight-in with traffic — 3 variations.
func (c *ATCComposer) StraightInSequenced(callsign, activeRunway string, altimeterInHg float64, trafficAhead int) string {
	rwy := spellRunway(activeRunway)
	alt := formatAltimeter(altimeterInHg)
	seq := numberWord(trafficAhead + 1)
	return pick([]string{
		fmt.Sprintf("%s, %s, straight-in runway %s approved, altimeter %s, number %s, reduce to slowest practical speed, report final.", callsign, c.towerCallsign, rwy, alt, seq),
		fmt.Sprintf("%s, %s, cleared straight-in runway %s, number %s, altimeter %s, reduce speed, call final.", callsign, c.towerCallsign, rwy, seq, alt),
		fmt.Sprintf("%s, %s, number %s straight-in runway %s, altimeter %s, slow to approach speed, report final.", callsign, c.towerCallsign, seq, rwy, alt),
	})
}

// RunwayVacated acknowledges runway clear — 3 variations.
func (c *ATCComposer) RunwayVacated(callsign, activeRunway string) string {
	rwy := spellRunway(activeRunway)
	return pick([]string{
		fmt.Sprintf("%s, %s, runway %s clear, taxi to parking.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, roger clear of runway %s, taxi to parking at your discretion.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, runway %s is clear, welcome back, taxi to parking.", callsign, c.towerCallsign, rwy),
	})
}

// RunwayVacatedParking is RunwayVacated with a parking spot assigned
// (airfield.ParkingFirst..ParkingLast), spoken by speaker ("Senaki Ground";
// "" = the tower); via is the taxi route ("Bravo, then November", "" = none)
// — 3 variations.
func (c *ATCComposer) RunwayVacatedParking(callsign, speaker, activeRunway string, spot int, via string) string {
	if speaker == "" {
		speaker = c.towerCallsign
	}
	rwy := spellRunway(activeRunway)
	route := parkingRoute(via)
	return pick([]string{
		fmt.Sprintf("%s, %s, runway %s clear, taxi to parking spot %d%s.", callsign, speaker, rwy, spot, route),
		fmt.Sprintf("%s, %s, roger clear of runway %s, parking spot %d%s.", callsign, speaker, rwy, spot, route),
		fmt.Sprintf("%s, %s, welcome back, taxi to spot %d%s.", callsign, speaker, spot, route),
	})
}

// FlightParking gives every jet of a multi-ship flight its spot, spoken by
// speaker ("" = the tower): "Raider 301 spot 12, Raider 302 spot 13" when the
// wingmen were named, else "spots 12 and 13". activeRunway "" = not just off
// the runway (a taxi-to-parking request). The address gets "flight" from the
// controller - 2 variations.
func (c *ATCComposer) FlightParking(callsign, speaker, activeRunway string, spots []int, names []string, via string) string {
	if speaker == "" {
		speaker = c.towerCallsign
	}
	named := len(names) == len(spots)
	for _, n := range names {
		if n == "" {
			named = false
		}
	}
	var list string
	if named {
		parts := make([]string, len(spots))
		for i, sp := range spots {
			parts[i] = fmt.Sprintf("%s spot %d", names[i], sp)
		}
		list = strings.Join(parts, ", ")
	} else {
		parts := make([]string, len(spots))
		for i, sp := range spots {
			parts[i] = fmt.Sprint(sp)
		}
		list = "spots " + strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
	}
	route := parkingRoute(via)
	if activeRunway != "" {
		return pick([]string{
			fmt.Sprintf("%s, %s, runway %s clear, taxi to parking, %s%s.", callsign, speaker, spellRunway(activeRunway), list, route),
			fmt.Sprintf("%s, %s, welcome back, %s%s.", callsign, speaker, list, route),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, taxi to parking, %s%s.", callsign, speaker, list, route),
		fmt.Sprintf("%s, %s, roger, %s%s.", callsign, speaker, list, route),
	})
}

// TaxiToParking answers "request taxi to parking", spoken by speaker ("" =
// the tower). spot == 0 when the field has no parking spots — 3 variations.
func (c *ATCComposer) TaxiToParking(callsign, speaker string, spot int, via string) string {
	if speaker == "" {
		speaker = c.towerCallsign
	}
	if spot == 0 {
		return pick([]string{
			fmt.Sprintf("%s, %s, taxi to parking at your discretion.", callsign, speaker),
			fmt.Sprintf("%s, %s, roger, taxi to parking.", callsign, speaker),
			fmt.Sprintf("%s, %s, welcome back, taxi to parking.", callsign, speaker),
		})
	}
	route := parkingRoute(via)
	return pick([]string{
		fmt.Sprintf("%s, %s, taxi to parking spot %d%s.", callsign, speaker, spot, route),
		fmt.Sprintf("%s, %s, roger, parking spot %d%s.", callsign, speaker, spot, route),
		fmt.Sprintf("%s, %s, welcome back, taxi to spot %d%s.", callsign, speaker, spot, route),
	})
}

func parkingRoute(via string) string {
	if via == "" {
		return ""
	}
	return " via " + via
}

// TouchdownAck answers "wheels down" / "touchdown": landed, not yet clear of
// the runway (operator 2026-10-16: "Raider XXX, Tower copy report clear
// active" or variation) — 3 variations.
func (c *ATCComposer) TouchdownAck(callsign, activeRunway string) string {
	rwy := spellRunway(activeRunway)
	return pick([]string{
		fmt.Sprintf("%s, %s, copy, report clear of the active.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, roger wheels down, report clear of runway %s.", callsign, c.towerCallsign, rwy),
		fmt.Sprintf("%s, %s, copy, report runway vacated.", callsign, c.towerCallsign),
	})
}

// EmergencyAck acknowledges emergency — 3 variations.
func (c *ATCComposer) EmergencyAck(callsign, activeRunway string, windFromMag, windKts, altimeterInHg float64) string {
	rwy := spellRunway(activeRunway)
	wind := formatWind(windFromMag, windKts)
	alt := formatAltimeter(altimeterInHg)
	return pick([]string{
		fmt.Sprintf("%s, %s, emergency acknowledged, runway %s is yours, wind %s, altimeter %s, cleared to land, crash crew is standing by.", callsign, c.towerCallsign, rwy, wind, alt),
		fmt.Sprintf("%s, %s, roger mayday, all traffic hold, runway %s cleared, wind %s, altimeter %s, cleared immediate landing, emergency services are alerted.", callsign, c.towerCallsign, rwy, wind, alt),
		fmt.Sprintf("%s, %s, emergency acknowledged, you have runway %s, wind %s, altimeter %s, cleared to land, say souls on board and fuel state.", callsign, c.towerCallsign, rwy, wind, alt),
	})
}

// ProceedToRunway clears from hold short with takeoff clearance — 4 variations.
// position is the aircraft's slot in the active-departure queue (1 = first).
func (c *ATCComposer) ProceedToRunway(callsign, activeRunway string, windFromMag, windKts float64, trafficOnFinal, position int) string {
	rwy := spellRunway(activeRunway)
	wind := formatWind(windFromMag, windKts)
	trafficNote := ""
	if trafficOnFinal > 0 {
		trafficNote = fmt.Sprintf(", traffic on final runway %s", rwy)
	}
	if position < 1 {
		position = 1
	}
	pos := numberWord(position)
	return pick([]string{
		fmt.Sprintf("%s, %s, proceed to runway %s, wind %s%s, cleared for takeoff. Report airborne when clear.", callsign, c.towerCallsign, rwy, wind, trafficNote),
		fmt.Sprintf("%s, %s, enter and line up runway %s, wind %s%s, cleared for takeoff. Report airborne when clear.", callsign, c.towerCallsign, rwy, wind, trafficNote),
		fmt.Sprintf("%s, %s, runway %s is yours, wind %s%s, cleared for takeoff. Report airborne when clear.", callsign, c.towerCallsign, rwy, wind, trafficNote),
		fmt.Sprintf("%s, %s, number %s, runway %s, wind %s%s, cleared for takeoff. Report airborne when clear.", callsign, c.towerCallsign, pos, rwy, wind, trafficNote),
	})
}

// AltimeterCheck issues a proactive altimeter reminder — 3 variations.
func (c *ATCComposer) AltimeterCheck(callsign string, altimeterInHg float64) string {
	alt := formatAltimeter(altimeterInHg)
	return pick([]string{
		fmt.Sprintf("%s, %s, check altimeter, %s.", callsign, c.towerCallsign, alt),
		fmt.Sprintf("%s, %s, altimeter %s, acknowledge.", callsign, c.towerCallsign, alt),
		fmt.Sprintf("%s, %s, set altimeter %s.", callsign, c.towerCallsign, alt),
	})
}

// RadarCheck reads back the pilot's Tacview-derived position: angels (alt/1000),
// range from tower in nm, and true bearing from tower (0..359 degrees).
func (c *ATCComposer) RadarCheck(callsign string, angels, distNm, bearingDeg int) string {
	ang := numberWord(angels)
	dist := milesToWord(distNm)
	brg := bearingWord(bearingDeg)
	return pick([]string{
		fmt.Sprintf("%s, %s, you are at angels %s and %s from tower on a bearing of %s.", callsign, c.towerCallsign, ang, dist, brg),
		fmt.Sprintf("%s, %s, radar contact, angels %s, %s, bearing %s from the field.", callsign, c.towerCallsign, ang, dist, brg),
		fmt.Sprintf("%s, %s, I have you angels %s, range %s, bearing %s.", callsign, c.towerCallsign, ang, dist, brg),
	})
}

// RadarCheckNoContact responds to a radar check when no Tacview track exists
// for the calling aircraft.
func (c *ATCComposer) RadarCheckNoContact(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, negative radar contact, say position.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, no radar contact at this time, say position and altitude.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, unable radar contact, say your position.", callsign, c.towerCallsign),
	})
}

// MarshalRadarCheck — Marshal-flavored radar check ("from mother").
func (c *ATCComposer) MarshalRadarCheck(callsign string, angels, distNm, bearingDeg int) string {
	ang := numberWord(angels)
	dist := milesToWord(distNm)
	brg := bearingWord(bearingDeg)
	return pick([]string{
		fmt.Sprintf("%s, %s, radar contact, angels %s, range %s, bearing %s from mother.", callsign, c.towerCallsign, ang, dist, brg),
		fmt.Sprintf("%s, %s, I have you on radar, angels %s, %s from mother, bearing %s.", callsign, c.towerCallsign, ang, dist, brg),
		fmt.Sprintf("%s, %s, radar contact angels %s, %s on the %s from mother.", callsign, c.towerCallsign, ang, dist, brg),
	})
}

// MarshalRadarCheckNoContact — Marshal "no radar contact" response.
func (c *ATCComposer) MarshalRadarCheckNoContact(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, negative radar contact, say posit relative mother.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, no radar contact, say your range and bearing from mother.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, unable radar contact, say posit.", callsign, c.towerCallsign),
	})
}

// MarshalCheckIn answers a bare "checking in" on the Marshal freq, before the
// pilot has given marking mom's. Gives the radar picture when Tacview has the
// caller and asks for marking mom's and state. Deliberately no stack slot: a
// check-in alone doesn't say whether the jet is recovering.
func (c *ATCComposer) MarshalCheckIn(callsign string, angels, distNm, bearingDeg int, radarFound bool) string {
	// Operator 2026-11-21: a bare check-in gets "copy checkin" plus the radar
	// position, with no prompt for marking mom's.
	if radarFound {
		return fmt.Sprintf("%s, %s, copy checkin, radar contact, angels %s, %s from mother, bearing %s.", callsign, c.towerCallsign, numberWord(angels), milesToWord(distNm), bearingWord(bearingDeg))
	}
	return fmt.Sprintf("%s, %s, copy checkin.", callsign, c.towerCallsign)
}

// SequencedInitialAck — Tacview-aware initial ack with named traffic ahead.
// Carries the same 3-10-12 pattern-altitude / direction-of-traffic elements as
// InboundAck, since this is the same arrival call with a lead aircraft named.
func (c *ATCComposer) SequencedInitialAck(callsign string, distNm int, activeRunway string, patternAltFt int, breakDirection string, altimeterInHg float64, seqNum int, leadCallsign string, leadDistNm int) string {
	rwy := spellRunway(activeRunway)
	seq := numberWord(seqNum)
	lead := numberWord(leadDistNm)
	pattern := ""
	if inboundPatternInfo {
		pattern = patternClause(patternAltFt, breakDirection)
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, number %s, follow %s, %s miles in trail, runway %s%s, report initial.", callsign, c.towerCallsign, seq, leadCallsign, lead, rwy, pattern),
		fmt.Sprintf("%s, %s, number %s, traffic is %s, %s miles ahead, runway %s%s, report initial.", callsign, c.towerCallsign, seq, leadCallsign, lead, rwy, pattern),
		fmt.Sprintf("%s, number %s, follow %s, runway %s%s, report initial.", callsign, seq, leadCallsign, rwy, pattern),
	})
}

// ShortFinalSequenced — pilot calls short final but traffic ahead, give sequence.
func (c *ATCComposer) ShortFinalSequenced(callsign, activeRunway string, seqNum int) string {
	rwy := spellRunway(activeRunway)
	seq := numberWord(seqNum)
	return pick([]string{
		fmt.Sprintf("%s, %s, number %s, report short final.", callsign, c.towerCallsign, seq),
		fmt.Sprintf("%s, %s, number %s for runway %s, short final.", callsign, c.towerCallsign, seq, rwy),
		fmt.Sprintf("%s, number %s, short final runway %s.", callsign, seq, rwy),
	})
}

// AltitudeClearance responds to a pilot requesting altitude check.
// If tacviewAltFt > 0 we read back their actual altitude from Tacview.
func (c *ATCComposer) AltitudeClearance(callsign, activeRunway string, altimeterInHg float64, tacviewAltFt int) string {
	alt := formatAltimeter(altimeterInHg)
	if tacviewAltFt > 0 {
		actual := spellAltitudeFt(tacviewAltFt)
		return pick([]string{
			fmt.Sprintf("%s, %s, radar shows you at %s feet, altimeter %s, maintain VFR.", callsign, c.towerCallsign, actual, alt),
			fmt.Sprintf("%s, %s, indicating %s feet, altimeter %s.", callsign, c.towerCallsign, actual, alt),
			fmt.Sprintf("%s, %s, you are at %s feet, altimeter %s, maintain VFR.", callsign, c.towerCallsign, actual, alt),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, altimeter %s, maintain VFR.", callsign, c.towerCallsign, alt),
		fmt.Sprintf("%s, %s, altimeter %s, VFR altitude at pilot discretion.", callsign, c.towerCallsign, alt),
		fmt.Sprintf("%s, %s, altimeter %s, no altitude restrictions.", callsign, c.towerCallsign, alt),
	})
}

// SequencedClearedToLand removed — no controller path called it. The
// runway-just-vacated case falls through to ClearedToLand, which now carries
// the wind and the wheels-down check anyway.


// The Command* methods speak as c.towerCallsign, so Command builds its
// composer with the channel name (--command-name) to keep the station ID
// matching the rest of its replies.

// CommandFenceIn — 3 aggressive variations per fuel state scenario.
func (c *ATCComposer) CommandFenceIn(callsign string, fuelState float64) string {
	if fuelState > 0 {
		s := fmt.Sprintf("%.1f", fuelState)
		return pick([]string{
			fmt.Sprintf("%s, %s, state %s, fence in, go kick some ass.", callsign, c.towerCallsign, s),
			fmt.Sprintf("%s, %s, copy, state %s, fence in, make it hurt.", callsign, c.towerCallsign, s),
			fmt.Sprintf("%s, %s, state %s, fence in, go get some.", callsign, c.towerCallsign, s),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, fence in, go kick some ass.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, copy, fence in, make it hurt.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, fence in, go get some.", callsign, c.towerCallsign),
	})
}

// CommandFenceOut — 3 variations per fuel state scenario.
func (c *ATCComposer) CommandFenceOut(callsign string, fuelState float64) string {
	if fuelState > 0 {
		s := fmt.Sprintf("%.1f", fuelState)
		if fuelState < 2.0 {
			return pick([]string{
				fmt.Sprintf("%s, %s, state %s, fence out, bingo, get your ass back now.", callsign, c.towerCallsign, s),
				fmt.Sprintf("%s, %s, copy, state %s, you are bingo, expedite recovery.", callsign, c.towerCallsign, s),
				fmt.Sprintf("%s, %s, state %s, fence out, low state, move it.", callsign, c.towerCallsign, s),
			})
		}
		return pick([]string{
			fmt.Sprintf("%s, %s, state %s, fence out, good work, proceed recovery.", callsign, c.towerCallsign, s),
			fmt.Sprintf("%s, %s, copy, state %s, fence out, well done, RTB.", callsign, c.towerCallsign, s),
			fmt.Sprintf("%s, %s, state %s, fence out, nice work, come on home.", callsign, c.towerCallsign, s),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, fence out, good work, proceed recovery.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, copy, fence out, well done, RTB.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, fence out, nice work, come on home.", callsign, c.towerCallsign),
	})
}

// CommandFuelState — 3 variations per fuel state scenario.
func (c *ATCComposer) CommandFuelState(callsign string, fuelState float64) string {
	if fuelState <= 0 {
		return fmt.Sprintf("%s, %s, say state again.", callsign, c.towerCallsign)
	}
	s := fmt.Sprintf("%.1f", fuelState)
	if fuelState < 2.0 {
		return pick([]string{
			fmt.Sprintf("%s, %s, state %s, you are bingo, get your ass back now.", callsign, c.towerCallsign, s),
			fmt.Sprintf("%s, %s, copy state %s, bingo, expedite recovery.", callsign, c.towerCallsign, s),
			fmt.Sprintf("%s, %s, state %s, low state, move it.", callsign, c.towerCallsign, s),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, copy state %s.", callsign, c.towerCallsign, s),
		fmt.Sprintf("%s, %s, state %s, copy.", callsign, c.towerCallsign, s),
		fmt.Sprintf("%s, %s, roger, state %s.", callsign, c.towerCallsign, s),
	})
}

// ── Deckboss Composer Methods ─────────────────────────────────────────────────

// DeckbossCatAssign — assigns a cat to an incoming green jet.
// DeckbossUnderTension — aircraft on cat, under tension. Deckboss does not
// call the shot: the launch is the shooter's, so the ack tells the pilot to
// run the engines up and wait for the shooter's signal rather than issuing a
// "clear to launch" from the radio. Operator 2026-12-14: every under-tension
// ack ends "roll it out and spin it up, shooter's discretion".
func (c *ATCComposer) DeckbossUnderTension(callsign string, catNum int) string {
	cat := numberWord(catNum)
	return pick([]string{
		fmt.Sprintf("%s, Deckboss, under tension cat %s, roll it out and spin it up, shooter's discretion.", callsign, cat),
		fmt.Sprintf("%s, Deckboss, copy under tension, roll it out and spin it up, shooter's discretion.", callsign),
	})
}

// DeckbossCopyAirborne — acks the just-launched pilot's airborne call and
// pushes them to Marshal, who owns the departure until they are clear of the
// zone. Deckboss issued no handoff at all between 2026-08-06 and 2026-08-16
// (the ack was a bare "copy airborne"); the handoff is back, but aimed at
// Marshal rather than straight at Command, so departures now leave the deck
// freq on a defined chain: Deckboss → Marshal → Command.
//
// toName/freqMHz come from --handoff-marshal-name / --handoff-marshal-freq.
// With the frequency at 0 (handoff disabled) this degrades to the bare ack,
// so turning the flag off restores the old behaviour exactly. 3 variations.
func (c *ATCComposer) DeckbossCopyAirborne(callsign, toName string, freqMHz float64) string {
	if toName == "" || freqMHz <= 0 {
		return fmt.Sprintf("%s, Deckboss, copy airborne.", callsign)
	}
	dest := fmt.Sprintf("%s, %s", toName, spellFrequency(freqMHz))
	return pick([]string{
		fmt.Sprintf("%s, Deckboss, copy airborne, push %s.", callsign, dest),
		fmt.Sprintf("%s, Deckboss, copy airborne, switch %s.", callsign, dest),
		fmt.Sprintf("%s, Deckboss, copy airborne, contact %s.", callsign, dest),
	})
}

// PaddlesGreenDeck answers the landed jet's "green deck" (clear of the landing
// area) on the Paddles net and sends him to Deckboss for the deck (operator
// 2026-10-18: "once you say green deck have LSO hand you off to deckboss").
// callsign "" leaves it out; freqMHz <= 0 leaves the frequency out.
func PaddlesGreenDeck(callsign string, freqMHz float64) string {
	dest := "Deckboss"
	if freqMHz > 0 {
		dest = fmt.Sprintf("Deckboss, %s", spellFrequency(freqMHz))
	}
	if callsign == "" {
		return fmt.Sprintf("Paddles, roger green deck, contact %s.", dest)
	}
	return fmt.Sprintf("%s, Paddles, roger green deck, contact %s.", callsign, dest)
}

// MarshalDepartureClear answers the departing pilot's "clear seven miles"
// check-in on the Marshal freq: Marshal releases them from the carrier's
// control zone and pushes them to Command for tasking. This is the outbound
// counterpart to MarshalAckDME, which acks the same distance shape for
// aircraft recovering *to* the boat — see isDepartureClearCall in marshal.go
// for how the two are told apart.
//
// zone is the control-zone name ("Union"), toName/freqMHz/preset come from
// the --handoff-command-* flags. Frequency and preset are each omitted when
// empty, so a rig that wants the short "push command for tasking" call can get
// it with --handoff-command-freq=0 --handoff-command-preset="". 3 variations.
func (c *ATCComposer) MarshalDepartureClear(callsign, zone, toName string, freqMHz float64, preset string) string {
	dest := toName
	if freqMHz > 0 {
		dest = fmt.Sprintf("%s, %s", dest, spellFrequency(freqMHz))
	}
	if preset != "" {
		dest = fmt.Sprintf("%s, %s", dest, preset)
	}
	clear := "clear of the control zone"
	if zone != "" {
		clear = fmt.Sprintf("clear of %s control zone", zone)
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, %s, push %s, for tasking.", callsign, c.towerCallsign, clear, dest),
		fmt.Sprintf("%s, %s, roger, %s, switch %s, for tasking.", callsign, c.towerCallsign, clear, dest),
		fmt.Sprintf("%s, %s, %s, contact %s, for tasking, good hunting.", callsign, c.towerCallsign, clear, dest),
	})
}

// DeckbossCatClear — cat has cleared after launch, advance conga. Handler
// prepends the next-up pilot callsign so the full TX comes out as
// "Raider 04, Deckboss, cat one is clear." — role identifier inside the
// response makes it unambiguous to the next-up pilot who's calling them.
func (c *ATCComposer) DeckbossCatClear(catNum, recCase int) string {
	cat := numberWord(catNum)
	return pick([]string{
		fmt.Sprintf("Deckboss, cat %s is clear", cat),
		fmt.Sprintf("Deckboss, cat %s clear, deck is moving", cat),
		fmt.Sprintf("Deckboss, cat %s off the deck", cat),
	}) + DeckbossDepartureCase(recCase)
}

// DeckbossBolterPattern — pilot remaining in bolter pattern for trap
// practice. Deckboss acks and hands the pilot to the LSO, who owns the
// recovery pattern and grades the passes; no state change on the deck.
func (c *ATCComposer) DeckbossBolterPattern(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, Deckboss, copy remain in bolter, contact LSO.", callsign),
		fmt.Sprintf("%s, Deckboss, roger bolter pattern, hand off to LSO.", callsign),
		fmt.Sprintf("%s, Deckboss, copy bolter, switch to LSO.", callsign),
	})
}

// DeckbossAdvanceConga — a cat opened up, pull next from conga.
// DeckbossCongaHold — cats full, hold in conga line.
// DeckbossDeckFull — conga line also full, hold clear.
func (c *ATCComposer) DeckbossDeckFull(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, Deckboss, deck is full, hold clear of the bow.", callsign),
		fmt.Sprintf("%s, Deckboss, no room on deck, hold your position.", callsign),
		fmt.Sprintf("%s, Deckboss, deck is saturated, hold clear, standby.", callsign),
	})
}

// DeckbossRadioCheck — radio check response.
// ── Deckboss Composer Methods ─────────────────────────────────────────────────

// DeckbossCatAssignment clears a green jet to its cat. recCase (1-3) adds the
// departure case on the end, "case one departure" (operator 2026-12-20); 0 =
// not known, left out.
func (c *ATCComposer) DeckbossCatAssignment(callsign string, catNum, recCase int) string {
	cat := numberWord(catNum)
	return pick([]string{
		fmt.Sprintf("%s, Deckboss, cleared to cat %s", callsign, cat),
		fmt.Sprintf("%s, Deckboss, cat %s is yours, taxi forward", callsign, cat),
		fmt.Sprintf("%s, Deckboss, proceed to cat %s", callsign, cat),
	}) + DeckbossDepartureCase(recCase)
}

// DeckbossDepartureCase is the end of a cat clearance: ", case two departure."
// for recCase 1-3, else just ".".
func DeckbossDepartureCase(recCase int) string {
	if recCase < 1 || recCase > 3 {
		return "."
	}
	return fmt.Sprintf(", case %s departure.", numberWord(recCase))
}


func (c *ATCComposer) DeckbossCongaLine(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, Deckboss, all cats engaged, proceed to conga line, standby for assignment.", callsign),
		fmt.Sprintf("%s, Deckboss, cats are full, join the conga line, we'll get you up.", callsign),
		fmt.Sprintf("%s, Deckboss, no cats available, conga line, standby.", callsign),
	})
}

// DeckbossDeckFull — conga line full, hold clear.

func (c *ATCComposer) DeckbossStandby(callsign string, position int) string {
	pos := numberWord(position)
	return pick([]string{
		fmt.Sprintf("%s, Deckboss, you are number %s in the conga, standby.", callsign, pos),
		fmt.Sprintf("%s, Deckboss, hold position, number %s in line.", callsign, pos),
	})
}

// ── Marshal Composer Methods ──────────────────────────────────────────────────

// marshalWeatherPhrase summarises ceiling + visibility into a short Marshal-style
// weather call. Falls back to "weather clear, visibility ten" if inputs are zero.
func marshalWeatherPhrase(ceilingFt, visNm float64) string {
	// Visibility wording
	visWord := "ten"
	switch {
	case visNm <= 0:
		visWord = "ten"
	case visNm < 1:
		visWord = "less than one"
	case visNm < 3:
		visWord = fmt.Sprintf("%.0f", visNm)
	case visNm >= 10:
		visWord = "ten plus"
	default:
		visWord = numberWord(int(visNm))
	}

	// Ceiling wording
	switch {
	case ceilingFt <= 0 || ceilingFt >= 10000:
		return fmt.Sprintf("ceiling unrestricted, visibility %s", visWord)
	case ceilingFt >= 3000:
		return fmt.Sprintf("ceiling %s thousand scattered, visibility %s", numberWord(int(ceilingFt/1000)), visWord)
	case ceilingFt >= 1000:
		return fmt.Sprintf("ceiling %s thousand broken, visibility %s", numberWord(int(ceilingFt/1000)), visWord)
	default:
		return fmt.Sprintf("ceiling %s hundred overcast, visibility %s", numberWord(int(ceilingFt/100)), visWord)
	}
}

// CaseLabel maps a recovery case number (1/2/3) to the spoken phrase used in
// Marshal radio calls.
func CaseLabel(caseNum int) string {
	switch caseNum {
	case 1:
		return "Case One"
	case 2:
		return "Case Two"
	case 3:
		return "Case Three"
	}
	return "Case One"
}

// MarshalMarkingMom — initial marshal contact with weather, Case, BRC, altimeter,
// and stack altitude assignment. recoveryCase is the spoken Case label
// ("Case One" / "Case Two" / "Case Three") derived from live state by the
// caller. brc = carrier heading in degrees, -1 if unknown. If radarFound,
// prepends a "I have you on radar at angels X, range Y, bearing Z from mother"
// line built from live Tacview position relative to the carrier.
func (c *ATCComposer) MarshalMarkingMom(callsign string, position, stackAngels int, altimeterInHg, ceilingFt, visNm, brc float64,
	radarAngels, radarDistNm, radarBearingDeg int, radarFound bool, recoveryCase string) string {
	ang := numberWord(stackAngels)
	alt := formatAltimeter(altimeterInHg)
	wx := marshalWeatherPhrase(ceilingFt, visNm)

	recovery := recoveryCase
	if recovery == "" {
		recovery = "Case One"
	}

	// BRC phrase — omitted if carrier heading unknown
	brcStr := ""
	if brc >= 0 {
		brcStr = ", BRC " + brcSpeech(brc)
	}

	// Radar readback phrase from carrier — only if Tacview shows the caller
	radarStr := ""
	if radarFound {
		rAng := numberWord(radarAngels)
		rDist := milesToWord(radarDistNm)
		rBrg := bearingWord(radarBearingDeg)
		radarStr = pick([]string{
			fmt.Sprintf(" radar contact, angels %s, range %s, bearing %s from mother,", rAng, rDist, rBrg),
			fmt.Sprintf(" I have you on radar, angels %s, %s from mother, bearing %s,", rAng, rDist, rBrg),
			fmt.Sprintf(" radar contact angels %s, %s on the %s,", rAng, rDist, rBrg),
		})
	}

	return pick([]string{
		fmt.Sprintf("%s, " + c.towerCallsign + ",%s mother's weather %s, expect %s recovery%s, altimeter %s, Marshal at angels %s, report see me at ten.",
			callsign, radarStr, wx, recovery, brcStr, alt, ang),
		fmt.Sprintf("%s, " + c.towerCallsign + ",%s %s recovery, mother %s%s, altimeter %s, Marshal at angels %s, report see me at ten.",
			callsign, radarStr, recovery, wx, brcStr, alt, ang),
		fmt.Sprintf("%s, " + c.towerCallsign + ",%s %s, %s%s, altimeter %s, Marshal at angels %s, report see me at ten.",
			callsign, radarStr, recovery, wx, brcStr, alt, ang),
		fmt.Sprintf("%s, " + c.towerCallsign + ",%s mother %s, %s recovery%s, altimeter %s, Marshal at angels %s, report see me at ten.",
			callsign, radarStr, wx, recovery, brcStr, alt, ang),
	})
}

// MarshalMarkingMomCase3 — Case 3 (night/IMC) marking-mom variant. Issues the
// holding clearance per the kneeboard: assigned radial (reciprocal of BRC),
// assigned angels, expected approach time (minutes past the hour). No
// "Marshal at angels N, report see me at ten" tail — in Case 3 the pilot
// flies the holding pattern on the radial and reports established, not
// visual on mother. assignedRadial is 0-359 (spelled 3-digit). eatMinute is
// 0-59 (spelled 2-digit). brc < 0 → BRC clause omitted.
func (c *ATCComposer) MarshalMarkingMomCase3(callsign string, stackAngels, assignedRadial, eatMinute int,
	altimeterInHg, ceilingFt, visNm, brc float64,
	radarAngels, radarDistNm, radarBearingDeg int, radarFound bool) string {
	ang := numberWord(stackAngels)
	alt := formatAltimeter(altimeterInHg)
	wx := marshalWeatherPhrase(ceilingFt, visNm)
	rad := spellDigits3(assignedRadial)
	eat := spellDigits(eatMinute)
	dme := spellDigits(Case3HoldDME(stackAngels))

	brcStr := ""
	if brc >= 0 {
		brcStr = ", BRC " + brcSpeech(brc)
	}

	radarStr := ""
	if radarFound {
		rAng := numberWord(radarAngels)
		rDist := milesToWord(radarDistNm)
		rBrg := bearingWord(radarBearingDeg)
		radarStr = pick([]string{
			fmt.Sprintf(" radar contact, angels %s, range %s from the Abe, bearing %s,", rAng, rDist, rBrg),
			fmt.Sprintf(" I have you on radar, angels %s, %s from the Abe, bearing %s,", rAng, rDist, rBrg),
			fmt.Sprintf(" radar contact angels %s, %s from the Abe on the %s,", rAng, rDist, rBrg),
		})
	}

	return pick([]string{
		// The squadron's DimOn card 26: "marshal on the 287, 23 DME, angels 8,
		// expected approach time is 36".
		fmt.Sprintf("%s, "+c.towerCallsign+",%s mother's weather %s, Case Three recovery%s, altimeter %s, marshal on the %s, %s DME, angels %s, expect the Case Three CV-1 approach, expected approach time is %s, report established.",
			callsign, radarStr, wx, brcStr, alt, rad, dme, ang, eat),
		fmt.Sprintf("%s, "+c.towerCallsign+",%s Case Three, mother %s%s, altimeter %s, marshal on the %s radial, %s DME, angels %s, expect the Case Three CV-1 approach, expected approach time %s, report established.",
			callsign, radarStr, wx, brcStr, alt, rad, dme, ang, eat),
		fmt.Sprintf("%s, "+c.towerCallsign+",%s Case Three recovery, %s%s, altimeter %s, your marshal is the %s radial, %s DME, angels %s, expect the Case Three CV-1 approach, expected approach time is %s, report established.",
			callsign, radarStr, wx, brcStr, alt, rad, dme, ang, eat),
	})
}

// MarshalCopyCommencingCase3 — Case 3 commencing ack. Pilot is leaving the
// stack at EAT and starting the CV-1 descent profile; Marshal directs them
// to platform 5000 ft on the final bearing (BRC minus offset) and recites
// the current BRC for confirmation. No "3-mile initial paddles handoff"
// tail — in Case 3 the pilot reports platform next, then continues to the
// LSO ball call.
// finalBearing and brcDeg are 0-359 (spelled 3-digit). brcDeg < 0 → the
// BRC-confirm clause is omitted. fuelState > 0 → state included. radar → the
// ack opens "radar contact", as a carrier's approach control does (Master Arms
// Case III page, operator 2026-10-26).
func (c *ATCComposer) MarshalCopyCommencingCase3(callsign string, fuelState float64, finalBearing, brcDeg int, radar bool) string {
	fb := spellDigits3(finalBearing)
	brcStr := ""
	if brcDeg >= 0 {
		brcStr = ", confirm BRC " + brcSpeech(float64(brcDeg))
	}
	rc := ""
	if radar {
		rc = " radar contact,"
	}
	if fuelState > 0 {
		s := fmt.Sprintf("%.1f", fuelState)
		return pick([]string{
			fmt.Sprintf("%s, "+c.towerCallsign+", copy commencing,%s state %s, descend to platform five thousand, final bearing %s%s, report platform.", callsign, rc, s, fb, brcStr),
			fmt.Sprintf("%s, "+c.towerCallsign+", commencing,%s state %s, platform five thousand, final bearing %s%s, report platform.", callsign, rc, s, fb, brcStr),
			fmt.Sprintf("%s, "+c.towerCallsign+", roger commencing,%s state %s, descend platform, final bearing %s%s, call platform.", callsign, rc, s, fb, brcStr),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, "+c.towerCallsign+", copy commencing,%s descend to platform five thousand, final bearing %s%s, report platform.", callsign, rc, fb, brcStr),
		fmt.Sprintf("%s, "+c.towerCallsign+", commencing,%s platform five thousand, final bearing %s%s, report platform.", callsign, rc, fb, brcStr),
		fmt.Sprintf("%s, "+c.towerCallsign+", roger commencing,%s descend platform, final bearing %s%s, call platform.", callsign, rc, fb, brcStr),
	})
}

// MarshalAtPlatform — Case 3 platform ack. Pilot is passing 5000 ft descending
// inside ~20 nm. Marshal acks and re-recites the final bearing; from here
// the pilot continues to glideslope intercept and ball call (LSO territory).
func (c *ATCComposer) MarshalAtPlatform(callsign string, finalBearing int, sayPaddles bool) string {
	fb := spellDigits3(finalBearing)
	// Off radar Marshal cannot call the 3-mile handoff, so it is given here.
	tail := "."
	if sayPaddles {
		tail = ", at three miles contact paddles."
	}
	return pick([]string{
		fmt.Sprintf("%s, "+c.towerCallsign+", copy platform, final bearing %s%s", callsign, fb, tail),
		fmt.Sprintf("%s, "+c.towerCallsign+", roger platform, final bearing %s%s", callsign, fb, tail),
		fmt.Sprintf("%s, "+c.towerCallsign+", platform, final bearing %s%s", callsign, fb, tail),
	})
}

// MarshalCase3Paddles is the Case 3 handoff at three miles, from the radar
// picture: in Case 3 nobody calls a three-mile initial.
func (c *ATCComposer) MarshalCase3Paddles(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, "+c.towerCallsign+", three miles, approaching glide path, contact paddles, call the ball.", callsign),
		fmt.Sprintf("%s, "+c.towerCallsign+", three miles, approaching glide path, switch paddles, call the ball at three-quarters.", callsign),
	})
}

// MarshalCase3DirtyUp is the Case 3 call at eight miles on final.
func (c *ATCComposer) MarshalCase3DirtyUp(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, "+c.towerCallsign+", final radar contact, eight miles, dirty up, fly bullseye.", callsign),
		fmt.Sprintf("%s, "+c.towerCallsign+", eight miles, final radar contact, dirty up, fly bullseye.", callsign),
	})
}

// MarshalCase3Lock is the Case 3 call at six miles: ACLS locked on, asking
// for the needles (CQ Case III deck).
func (c *ATCComposer) MarshalCase3Lock(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, "+c.towerCallsign+", ACLS lock on, six miles, say needles.", callsign),
		fmt.Sprintf("%s, "+c.towerCallsign+", six miles, ACLS lock on, say needles.", callsign),
	})
}

// MarshalCase3Bolter is the Case 3 bolter pattern: straight ahead, climb to
// 1200, downwind at four miles, report abeam. what is "bolter" or "wave off"
// as the pilot called it, "" when seen on the radar.
func (c *ATCComposer) MarshalCase3Bolter(callsign, what string) string {
	if what != "" {
		what = "roger " + what + ", "
	}
	return fmt.Sprintf("%s, "+c.towerCallsign+", %sclimb to one thousand two hundred, at four miles turn downwind, report abeam.", callsign, what)
}

// MarshalCase3Abeam answers "abeam" in the bolter pattern: back to final at
// four miles past abeam, and Paddles again at three miles.
func (c *ATCComposer) MarshalCase3Abeam(callsign string, finalBearing int) string {
	return fmt.Sprintf("%s, "+c.towerCallsign+", roger abeam, four miles past abeam turn final, final bearing %s, intercept needles.", callsign, spellDigits3(finalBearing))
}

// MarshalNeedlesAck answers a Case 3 needles report; negative needles flies
// the ILS ("fly bullseye").
func (c *ATCComposer) MarshalNeedlesAck(callsign string, negative bool) string {
	if negative {
		return fmt.Sprintf("%s, "+c.towerCallsign+", roger negative needles, fly bullseye.", callsign)
	}
	return fmt.Sprintf("%s, "+c.towerCallsign+", concur, fly mode two.", callsign)
}

// MarshalApproachAck acknowledges "coupled" / "command control".
func (c *ATCComposer) MarshalApproachAck(callsign, what string) string {
	return fmt.Sprintf("%s, "+c.towerCallsign+", roger %s.", callsign, what)
}

// MarshalEstablishedAckCase3 — Case 3 established-in-hold ack. References EAT
// rather than Charlie/hold-for-Charlie — in Case 3 the commence trigger is the
// EAT clock, not deck-clear status. assignedRadial is 0-359, eatMinute 0-59.
func (c *ATCComposer) MarshalEstablishedAckCase3(callsign string, angels, assignedRadial, eatMinute int) string {
	ang := numberWord(angels)
	rad := spellDigits3(assignedRadial)
	eat := spellDigits(eatMinute)
	dme := spellDigits(Case3HoldDME(angels))
	return pick([]string{
		fmt.Sprintf("%s, "+c.towerCallsign+", roger established angels %s, marshal on the %s, %s DME, expected approach time is %s.", callsign, ang, rad, dme, eat),
		fmt.Sprintf("%s, "+c.towerCallsign+", copy established, %s radial, %s DME, angels %s, expected approach time %s.", callsign, rad, dme, ang, eat),
		fmt.Sprintf("%s, "+c.towerCallsign+", in the hold angels %s on the %s radial, %s DME, expected approach time is %s.", callsign, ang, rad, dme, eat),
	})
}

// MarshalPushTime answers a holding jet asking for its Case 3 approach time.
func (c *ATCComposer) MarshalPushTime(callsign string, eatMinute int) string {
	eat := spellDigits(eatMinute)
	return pick([]string{
		fmt.Sprintf("%s, "+c.towerCallsign+", expected approach time is %s.", callsign, eat),
		fmt.Sprintf("%s, "+c.towerCallsign+", your push time is %s.", callsign, eat),
	})
}

// MarshalNoPushTime answers a push time request outside Case 3: no approach
// times, the jet waits for Charlie.
func (c *ATCComposer) MarshalNoPushTime(callsign, caseLabel string) string {
	return fmt.Sprintf("%s, "+c.towerCallsign+", %s, no push time, hold for Charlie.", callsign, caseLabel)
}

// MarshalSayMarkingMoms asks a jet Marshal has no record of to check in.
func (c *ATCComposer) MarshalSayMarkingMoms(callsign string) string {
	return fmt.Sprintf("%s, "+c.towerCallsign+", not in my stack, say marking moms.", callsign)
}

// Case3HoldDME is a Case 3 holding fix's distance: angels plus 15 nm, so
// angels 6 holds at 21 DME and each slot up is a mile further out.
func Case3HoldDME(angels int) int { return angels + 15 }

// MarshalSayBRC responds to a pilot's "say BRC" / "request BRC" call.
// Returns the carrier's current Base Recovery Course (bow direction) as
// a 3-digit spoken heading, e.g. "three five seven". Falls back to
// "BRC unknown" if Tacview can't see the carrier.
func (c *ATCComposer) MarshalSayBRC(callsign string, brc float64) string {
	if brc < 0 {
		return pick([]string{
			fmt.Sprintf("%s, " + c.towerCallsign + ", BRC unknown, mother off scope.", callsign),
			fmt.Sprintf("%s, " + c.towerCallsign + ", standby — no radar contact on mother.", callsign),
		})
	}
	brcStr := brcSpeech(brc)
	return pick([]string{
		fmt.Sprintf("%s, " + c.towerCallsign + ", mother's BRC is %s.", callsign, brcStr),
		fmt.Sprintf("%s, " + c.towerCallsign + ", BRC %s.", callsign, brcStr),
		fmt.Sprintf("%s, " + c.towerCallsign + ", mother holding BRC %s.", callsign, brcStr),
	})
}

// MarshalRadarContact — acknowledges the pilot's visual-on-mother call
// ("see you at 10") and asks for the fuel state only (operator 2026-10-17:
// "just say state", altitude and range dropped).
func (c *ATCComposer) MarshalRadarContact(callsign string, distNm int) string {
	dist := numberWord(distNm)
	return pick([]string{
		fmt.Sprintf("%s, " + c.towerCallsign + ", visual carrier at %s miles, say state.", callsign, dist),
		fmt.Sprintf("%s, " + c.towerCallsign + ", roger visual on mother at %s, say state.", callsign, dist),
		fmt.Sprintf("%s, " + c.towerCallsign + ", copy visual at %s miles, say state.", callsign, dist),
	})
}

// MarshalCopyState — acknowledges fuel state.
func (c *ATCComposer) MarshalCopyState(callsign string, fuelState float64) string {
	s := fmt.Sprintf("%.1f", fuelState)
	if fuelState < 2.0 {
		return pick([]string{
			fmt.Sprintf("%s, " + c.towerCallsign + ", state %s, expedite recovery.", callsign, s),
			fmt.Sprintf("%s, " + c.towerCallsign + ", copy state %s, you are priority.", callsign, s),
			fmt.Sprintf("%s, " + c.towerCallsign + ", state %s, priority recovery.", callsign, s),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, " + c.towerCallsign + ", copy state %s.", callsign, s),
		fmt.Sprintf("%s, " + c.towerCallsign + ", state %s, copy.", callsign, s),
		fmt.Sprintf("%s, " + c.towerCallsign + ", roger, state %s.", callsign, s),
	})
}

// MarshalAckDME — pilot reports current DME from mother (e.g. "Marshal,
// Raider 39, 7 DME"). Pure ack; if Tacview has the caller, the response
// confirms radar contact. A fuel state in the same call ("angels 3, range 17,
// state 7.7") is read back with the DME; 0 means none given.
func (c *ATCComposer) MarshalAckDME(callsign string, distNm int, radar bool, fuelState float64) string {
	d := fmt.Sprintf("%d", distNm)
	if fuelState > 0 {
		s := fmt.Sprintf("%.1f", fuelState)
		if fuelState < 2.0 {
			return fmt.Sprintf("%s, "+c.towerCallsign+", %s DME, state %s, expedite recovery.", callsign, d, s)
		}
		if radar {
			return pick([]string{
				fmt.Sprintf("%s, "+c.towerCallsign+", radar contact, %s DME, state %s, continue.", callsign, d, s),
				fmt.Sprintf("%s, "+c.towerCallsign+", contact %s DME, copy state %s, continue.", callsign, d, s),
			})
		}
		return fmt.Sprintf("%s, "+c.towerCallsign+", roger, %s DME, state %s, continue.", callsign, d, s)
	}
	if radar {
		return pick([]string{
			fmt.Sprintf("%s, " + c.towerCallsign + ", radar contact, %s DME, continue.", callsign, d),
			fmt.Sprintf("%s, " + c.towerCallsign + ", paint you at %s DME, continue.", callsign, d),
			fmt.Sprintf("%s, " + c.towerCallsign + ", contact %s DME, continue.", callsign, d),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, " + c.towerCallsign + ", roger, %s DME, continue.", callsign, d),
		fmt.Sprintf("%s, " + c.towerCallsign + ", copy %s DME.", callsign, d),
		fmt.Sprintf("%s, " + c.towerCallsign + ", %s DME, continue.", callsign, d),
	})
}

// MarshalSignalCharlie - deck is clear, cleared to commence. States the signal
// and the current BRC; brc < 0 (carrier off scope) leaves the BRC out.
func (c *ATCComposer) MarshalSignalCharlie(callsign string, brc float64) string {
	if brc < 0 {
		return pick([]string{
			fmt.Sprintf("%s, %s, your signal is Charlie.", callsign, c.towerCallsign),
			fmt.Sprintf("%s, %s, signal Charlie.", callsign, c.towerCallsign),
		})
	}
	b := brcSpeech(brc)
	return pick([]string{
		fmt.Sprintf("%s, %s, your signal is Charlie, current BRC %s.", callsign, c.towerCallsign, b),
		fmt.Sprintf("%s, %s, signal Charlie, BRC %s.", callsign, c.towerCallsign, b),
	})
}

// MarshalCopyCommencing — pilot is commencing approach. Marshal acks and
// instructs the pilot to check in at the 3-mile initial; §6 `initial` is
// the actual paddles handoff. Pilot stays on Marshal freq until then.
func (c *ATCComposer) MarshalCopyCommencing(callsign string, fuelState float64) string {
	if fuelState > 0 {
		s := fmt.Sprintf("%.1f", fuelState)
		return pick([]string{
			fmt.Sprintf("%s, " + c.towerCallsign + ", copy commencing, state %s, switch to LSO, call three mile initial.", callsign, s),
			fmt.Sprintf("%s, " + c.towerCallsign + ", commencing, state %s, contact LSO, report three mile initial.", callsign, s),
			fmt.Sprintf("%s, " + c.towerCallsign + ", roger commencing, state %s, switch LSO, call three mile initial.", callsign, s),
		})
	}
	return pick([]string{
		fmt.Sprintf("%s, " + c.towerCallsign + ", copy commencing, switch to LSO, call three mile initial.", callsign),
		fmt.Sprintf("%s, " + c.towerCallsign + ", commencing, contact LSO, report three mile initial.", callsign),
		fmt.Sprintf("%s, " + c.towerCallsign + ", roger commencing, switch LSO, call three mile initial.", callsign),
	})
}

// MarshalPushButton — at 3nm initial, hands off to LSO. No TACAN button
// cited (pilots know to switch). This is the actual paddles handoff after
// the §5 commencing ack.
func (c *ATCComposer) MarshalPushButton(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, " + c.towerCallsign + ", contact paddles, good luck.", callsign),
		fmt.Sprintf("%s, " + c.towerCallsign + ", switch to paddles, good luck.", callsign),
		fmt.Sprintf("%s, " + c.towerCallsign + ", paddles has you, good luck.", callsign),
	})
}

// MarshalContact — LSO contact, marshal done.
func (c *ATCComposer) MarshalContact(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, " + c.towerCallsign + ", contact.", callsign),
		fmt.Sprintf("%s, " + c.towerCallsign + ", you have contact.", callsign),
		fmt.Sprintf("%s, " + c.towerCallsign + ", contact, good luck.", callsign),
	})
}

// MarshalEstablishedAck — pilot established in stack. Confirms entry with
// angels + position so the pilot can verify the slot.
func (c *ATCComposer) MarshalEstablishedAck(callsign string, angels, position int) string {
	ang := numberWord(angels)
	pos := numberWord(position)
	return pick([]string{
		fmt.Sprintf("%s, " + c.towerCallsign + ", entering stack at angels %s, position %s, hold for Charlie.", callsign, ang, pos),
		fmt.Sprintf("%s, " + c.towerCallsign + ", roger, in the stack angels %s at position %s, stand by for Charlie.", callsign, ang, pos),
		fmt.Sprintf("%s, " + c.towerCallsign + ", copy established, angels %s, position %s in the stack.", callsign, ang, pos),
	})
}

// MarshalCaseChange announces a recovery-case transition to all aircraft
// currently in the marshal stack. Non-addressed broadcast; pilots are
// expected to update their procedure on the next pattern.
func (c *ATCComposer) MarshalCaseChange(newCaseLabel string) string {
	return pick([]string{
		fmt.Sprintf("All marshal aircraft, " + c.towerCallsign + ", recovery is now %s, acknowledge on next push.", newCaseLabel),
		fmt.Sprintf("Stack, " + c.towerCallsign + ", be advised, mother is now recovering %s.", newCaseLabel),
		fmt.Sprintf("All stations " + c.towerCallsign + ", recovery case change, %s in effect, adjust procedure.", newCaseLabel),
	})
}

// MarshalTurningIntoWind is the heads-up when the ship starts turning into wind.
func (c *ATCComposer) MarshalTurningIntoWind(minutes int) string {
	return fmt.Sprintf("%s, all aircraft, mother is turning into wind, carrier recovery operations in effect for the next %d minutes, BRC to follow.", c.towerCallsign, minutes)
}

// MarshalRecoveryBRC is the one call to all aircraft after Turn Into Wind
// starts and the ship has settled. brc is magnetic; below 0 = not on scope.
func (c *ATCComposer) MarshalRecoveryBRC(brc float64) string {
	if brc < 0 {
		return ""
	}
	return fmt.Sprintf("%s, all aircraft, BRC %s.", c.towerCallsign, brcSpeech(brc))
}

// SpeedWarning warns an aircraft exceeding 350kt within 10nm — 3 variations.
func (c *ATCComposer) SpeedWarning(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, speed check, you are fast inside ten miles, reduce to three five zero or below.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, caution airspeed, reduce speed, three five zero knots max inside ten miles.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, you are showing fast, reduce to three five zero immediately, inside ten miles.", callsign, c.towerCallsign),
	})
}

// WindShift announces a runway change to all aircraft on tower freq when the
// wind shifts enough to make a different runway most-into-wind. Proactive
// broadcast — no addressed callsign.
func (c *ATCComposer) WindShift(activeRunway string, windFromMag, windKts float64) string {
	rwy := spellRunway(activeRunway)
	wind := formatWind(windFromMag, windKts)
	return pick([]string{
		fmt.Sprintf("All aircraft, %s, wind shift, runway in use is now %s, wind %s.", c.towerCallsign, rwy, wind),
		fmt.Sprintf("Notice all stations, %s advises runway change, runway in use is %s, wind %s.", c.towerCallsign, rwy, wind),
		fmt.Sprintf("Attention all aircraft, %s, runway in use is now %s, wind %s.", c.towerCallsign, rwy, wind),
	})
}

// ── Mode-aware responses ──────────────────────────────────────────────────────

// RedirectToStraightIn tells a VFR pilot to execute straight-in instead (IMC) — 3 var.
func (c *ATCComposer) RedirectToStraightIn(callsign, activeRunway string, altimeterInHg float64) string {
	rwy := spellRunway(activeRunway)
	alt := formatAltimeter(altimeterInHg)
	return pick([]string{
		fmt.Sprintf("%s, %s, negative overhead break, IMC conditions, straight-in only runway %s, altimeter %s, report ten mile final.", callsign, c.towerCallsign, rwy, alt),
		fmt.Sprintf("%s, %s, overhead break not authorized, IMC in effect, execute straight-in runway %s, altimeter %s, report ten mile final.", callsign, c.towerCallsign, rwy, alt),
		fmt.Sprintf("%s, %s, pattern not available, IMC conditions, straight-in runway %s approved, altimeter %s, call ten mile final.", callsign, c.towerCallsign, rwy, alt),
	})
}

// IMCContinueApproach tells a pilot to continue and report final (replaces downwind/base in IMC) — 3 var.
func (c *ATCComposer) IMCContinueApproach(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, roger, continue approach, report final.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, continue approach, call final.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, maintain approach, advise final.", callsign, c.towerCallsign),
	})
}

// IFRDistanceInitialAck removed — no controller path called it. The IFR/IMC
// arrival is served by IMCDistanceInitialAck, which redirects to a straight-in.


// IMCDistanceInitialAck redirects inbound to straight-in from initial call — 3 var.
func (c *ATCComposer) IMCDistanceInitialAck(callsign string, distNm int, activeRunway string, altimeterInHg float64, trafficAhead int) string {
	rwy := spellRunway(activeRunway)
	alt := formatAltimeter(altimeterInHg)
	dist := numberWord(distNm)
	seq := ""
	if trafficAhead > 0 {
		seq = fmt.Sprintf(", number %s", numberWord(trafficAhead+1))
	}
	return pick([]string{
		fmt.Sprintf("%s, %s, got you at %s miles, IMC conditions in effect, straight-in only runway %s, altimeter %s%s, report ten mile final.", callsign, c.towerCallsign, dist, rwy, alt, seq),
		fmt.Sprintf("%s, %s, %s miles, IMC in effect, execute straight-in runway %s, altimeter %s%s, call ten mile final.", callsign, c.towerCallsign, dist, rwy, alt, seq),
		fmt.Sprintf("%s, %s, roger %s miles, no pattern available IMC, straight-in runway %s%s, altimeter %s, report ten mile final.", callsign, c.towerCallsign, dist, rwy, seq, alt),
	})
}

// NightClearedToLand / NightBaseAck removed — they carried the gear reminder as
// a night-only variant and were never wired to a controller path, so no wheels
// check ever went out. The check is a day-and-night requirement at military
// fields, so it now lives in ClearedToLand / BaseAck behind a wheelsCheck flag
// that the controller suppresses once per approach.

// UnableToUnderstand — 3 variations.
func (c *ATCComposer) UnableToUnderstand(callsign string) string {
	return pick([]string{
		fmt.Sprintf("%s, %s, say again your request.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, unable to copy, say again.", callsign, c.towerCallsign),
		fmt.Sprintf("%s, %s, you were broken, say again.", callsign, c.towerCallsign),
	})
}

// ── Formatting helpers ─────────────────────────────────────────────────────────

// formatWind renders surface wind the way a controller speaks it: direction to
// the nearest ten degrees as three separate digits, the word "at", then the
// speed as separate digits. FAA JO 7110.65 2-10-1 omits the word "knots" — the
// unit is implied. Returns "calm" below 3 kt.
//
// Emitting spelled digits (not numerals) matters here: the response text is fed
// straight to TTS, and "270 at 15" is voiced as "two hundred seventy at fifteen"
// rather than "two seven zero at one five".
func formatWind(fromMag, kts float64) string {
	if kts < 3 {
		return "calm"
	}
	dir := int(math.Round(fromMag/10) * 10)
	if dir == 0 {
		dir = 360
	}
	// Speed is spoken with no leading zero — "at eight", not "at zero eight".
	return fmt.Sprintf("%s at %s", spellNumberDigits(dir, 3), spellNumberDigits(int(math.Round(kts)), 1))
}

// SpokenWind, SpokenAltimeter and SpokenHandoff are the tower's wording for
// lines written outside this package (AI flights, cmd/atc/tower_chatter.go).
func SpokenWind(fromMag, kts float64) string { return formatWind(fromMag, kts) }

func SpokenAltimeter(inHg float64) string { return formatAltimeter(inHg) }

// SpokenHandoff is "Keystone, two eight two point zero", "" without a handoff.
func SpokenHandoff(callsign string, freqMHz float64) string {
	if callsign == "" || freqMHz <= 0 {
		return ""
	}
	return callsign + ", " + spellFrequency(freqMHz)
}

func formatAltimeter(inHg float64) string {
	hundredths := int(math.Round(inHg * 100))
	return spellAltimeter(hundredths/100, hundredths%100)
}

// spellAltimeter renders an altimeter setting as four separate digits with no
// decimal — 29.92 becomes "two niner niner two". ATC never voices the decimal
// point in an altimeter setting (FAA JO 7110.65 2-7-2).
func spellAltimeter(whole, frac int) string {
	return fmt.Sprintf("%s %s", spellDigits(whole), spellDigits(frac))
}

// spellNumberDigits spells a non-negative integer digit-by-digit, zero-padded to
// at least width digits. Unlike spellDigits3 it does not wrap modulo 360, so a
// wind from 360 stays "three six zero" instead of collapsing to "zero zero zero".
func spellNumberDigits(n, width int) string {
	if n < 0 {
		n = 0
	}
	digits := fmt.Sprintf("%0*d", width, n)
	dw := map[rune]string{
		'0': "zero", '1': "one", '2': "two", '3': "three",
		'4': "four", '5': "five", '6': "six", '7': "seven",
		'8': "eight", '9': "niner",
	}
	words := make([]string, len(digits))
	for i, d := range digits {
		words[i] = dw[d]
	}
	return strings.Join(words, " ")
}

func spellDigits(n int) string {
	return spellNumberDigits(n, 2)
}

// spellDigits3 spells an integer as 3 digit words, left-padded with zeros.
// Used for headings/radials (e.g. 87 → "zero eight seven", 287 → "two eight
// seven"). Values are taken modulo 360 to keep the spoken value canonical.
func spellDigits3(n int) string {
	return spellNumberDigits(((n%360)+360)%360, 3)
}

func spellRunway(designator string) string {
	suffix := ""
	digits := designator
	if strings.HasSuffix(designator, "L") {
		suffix = " left"
		digits = designator[:len(designator)-1]
	} else if strings.HasSuffix(designator, "R") {
		suffix = " right"
		digits = designator[:len(designator)-1]
	} else if strings.HasSuffix(designator, "C") {
		suffix = " center"
		digits = designator[:len(designator)-1]
	}
	spoken := make([]string, len(digits))
	dw := map[rune]string{
		'0': "zero", '1': "one", '2': "two", '3': "three",
		'4': "four", '5': "five", '6': "six", '7': "seven",
		'8': "eight", '9': "niner",
	}
	for i, d := range digits {
		spoken[i] = dw[d]
	}
	return strings.Join(spoken, " ") + suffix
}

func numberWord(n int) string {
	words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}
	if n >= 0 && n < len(words) {
		return words[n]
	}
	return fmt.Sprintf("%d", n)
}

func milesToWord(nm int) string {
	if nm == 1 {
		return "1 mile"
	}
	return fmt.Sprintf("%s miles", numberWord(nm))
}

// bearingWord spells a 0..359 bearing as three digits (e.g. 270 → "two seven zero").
func bearingWord(deg int) string {
	deg = ((deg % 360) + 360) % 360
	digits := fmt.Sprintf("%03d", deg)
	parts := make([]string, 0, 3)
	for _, d := range digits {
		parts = append(parts, digitWords[d])
	}
	return strings.Join(parts, " ")
}

// spellAltitudeFt converts an altitude in feet to spoken form, per AIM 4-2-9:
// separate digits for the thousands at or above ten thousand, plus the hundreds
// when non-zero. e.g. 1500 → "one thousand five hundred", 2000 → "two thousand",
// 15000 → "one five thousand".
//
// numberWord only covers zero through ten and falls back to a numeral above
// that, which used to leak into the audio as "one thousand 500" — the hundreds
// and the high thousands are spelled explicitly here instead.
func spellAltitudeFt(ft int) string {
	if ft <= 0 {
		return "unknown"
	}
	thousands := ft / 1000
	hundreds := (ft % 1000) / 100
	result := ""
	if thousands > 0 {
		th := numberWord(thousands)
		if thousands > 10 {
			// "one five thousand", not "15 thousand".
			th = spellNumberDigits(thousands, 1)
		}
		result = th + " thousand"
	}
	if hundreds > 0 {
		if result != "" {
			result += " "
		}
		result += numberWord(hundreds) + " hundred"
	}
	if result == "" {
		// Below 100 ft — nothing a controller would voice, but keep it spoken.
		result = spellNumberDigits(ft, 1)
	}
	return result
}

func approachAngels(distNm, patternAltFt int) int {
	patternAngels := (patternAltFt / 1000) + 1
	switch {
	case distNm >= 25:
		return 5
	case distNm >= 15:
		return 4
	case distNm >= 10:
		return 3
	case distNm >= 5:
		return patternAngels + 1
	default:
		return patternAngels
	}
}

var digitWords = map[rune]string{
	'0': "zero", '1': "one", '2': "two", '3': "three",
	'4': "four", '5': "five", '6': "six", '7': "seven",
	'8': "eight", '9': "niner",
}

// SpellFrequency is a frequency as the controllers say it, for nets outside
// the composer (the tanker hand-off from Command).
func SpellFrequency(mhz float64) string { return spellFrequency(mhz) }

func spellFrequency(mhz float64) string {
	whole := int(mhz)
	frac := int(math.Round((mhz - float64(whole)) * 1000))
	wholeSpoken := ""
	for i, d := range fmt.Sprintf("%d", whole) {
		if i > 0 {
			wholeSpoken += " "
		}
		wholeSpoken += digitWords[d]
	}
	fracSpoken := "zero"
	if frac > 0 {
		fracSpoken = ""
		for i, d := range fmt.Sprintf("%03d", frac) {
			if i > 0 {
				fracSpoken += " "
			}
			fracSpoken += digitWords[d]
		}
		for strings.HasSuffix(fracSpoken, " zero") {
			fracSpoken = fracSpoken[:len(fracSpoken)-5]
		}
	}
	// "point", not "decimal" — decimal is the ICAO convention; US and US
	// military controllers say point, and every other role on this rig is
	// US-military flavoured.
	return wholeSpoken + " point " + fracSpoken
}

// MarshalReadbackCorrect confirms a pilot's BRC / marshal readback.
func (c *ATCComposer) MarshalReadbackCorrect(callsign string) string {
	// Just "readback correct" (operator 2026-11-22): no "report see you at ten" tacked on.
	return fmt.Sprintf("%s, %s, readback correct.", callsign, c.towerCallsign)
}

// MarshalReadbackWrong corrects a pilot's readback. brc < 0 / angels <= 0 mean
// that item was right (or not read back) and is left out.
func (c *ATCComposer) MarshalReadbackWrong(callsign string, brc float64, angels int) string {
	var parts []string
	if brc >= 0 {
		parts = append(parts, "BRC "+brcSpeech(brc))
	}
	if angels > 0 {
		parts = append(parts, "marshal at angels "+numberWord(angels))
	}
	return fmt.Sprintf("%s, %s, readback incorrect, %s.", callsign, c.towerCallsign, strings.Join(parts, ", "))
}

// brcSpeech spells a BRC one digit at a time with a pause between each,
// "zero... nine... six", so the TTS reads it slowly enough to copy down. An
// ellipsis holds longer than a comma (operator 2026-11-22, "slow down the
// speech when saying BRC"); a comma was the pause before.
func brcSpeech(brc float64) string {
	deg := int(math.Round(brc))
	deg = ((deg % 360) + 360) % 360
	return strings.Join(strings.Fields(bearingWord(deg)), "... ")
}
