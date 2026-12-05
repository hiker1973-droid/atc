package composer

import "fmt"

// Case II Marshal calls (cmd/atc/marshal_case2.go).

// MarshalMarkingMomCase2 is the Case II holding clearance: the Case III stack
// behind the ship, without the CV-1 approach.
func (c *ATCComposer) MarshalMarkingMomCase2(callsign string, stackAngels, assignedRadial, eatMinute int,
	altimeterInHg, ceilingFt, visNm, brc float64,
	radarAngels, radarDistNm, radarBearingDeg int, radarFound bool) string {
	brcStr := ""
	if brc >= 0 {
		brcStr = ", BRC " + brcSpeech(brc)
	}
	radarStr := ""
	if radarFound {
		radarStr = fmt.Sprintf(" radar contact, angels %s, %s from mother, bearing %s,",
			numberWord(radarAngels), milesToWord(radarDistNm), bearingWord(radarBearingDeg))
	}
	return fmt.Sprintf("%s, "+c.towerCallsign+",%s Case Two recovery, mother's weather %s%s, altimeter %s, marshal on the %s radial, %s DME, angels %s, expected approach time is %s, report established.",
		callsign, radarStr, marshalWeatherPhrase(ceilingFt, visNm), brcStr, formatAltimeter(altimeterInHg),
		spellDigits3(assignedRadial), spellDigits(Case3HoldDME(stackAngels)), numberWord(stackAngels), spellDigits(eatMinute))
}

// MarshalCopyCommencingCase2: down to platform on the BRC, call the ship in sight.
func (c *ATCComposer) MarshalCopyCommencingCase2(callsign string, fuelState float64, brc float64, radar bool) string {
	rc, st, brcStr := "", "", ""
	if radar {
		rc = " radar contact,"
	}
	if fuelState > 0 {
		st = fmt.Sprintf(" state %.1f,", fuelState)
	}
	if brc >= 0 {
		brcStr = " BRC " + brcSpeech(brc) + ","
	}
	return fmt.Sprintf("%s, "+c.towerCallsign+", copy commencing,%s%s descend to platform five thousand,%s report see you at ten.", callsign, rc, st, brcStr)
}

// MarshalPlatformCase2 answers "platform" in Case II.
func (c *ATCComposer) MarshalPlatformCase2(callsign string, brc float64) string {
	brcStr := ""
	if brc >= 0 {
		brcStr = " BRC " + brcSpeech(brc) + ","
	}
	return fmt.Sprintf("%s, "+c.towerCallsign+", copy platform,%s report see you at ten.", callsign, brcStr)
}

// MarshalSeeYouCase2 answers "see you at ten": the Case I pattern from here.
func (c *ATCComposer) MarshalSeeYouCase2(callsign string, fuelState float64) string {
	if fuelState > 0 {
		return fmt.Sprintf("%s, "+c.towerCallsign+", roger see you, state %.1f, report three mile initial.", callsign, fuelState)
	}
	return fmt.Sprintf("%s, "+c.towerCallsign+", roger see you, report three mile initial, say state.", callsign)
}

// MarshalNoVisualCase2 takes a jet that cannot see the ship down the final bearing.
func (c *ATCComposer) MarshalNoVisualCase2(callsign string, finalBearing int) string {
	return fmt.Sprintf("%s, "+c.towerCallsign+", roger negative visual, turn to final bearing %s, at or below one thousand two hundred, dirty up, fly bullseye, expect paddles at three miles.", callsign, spellDigits3(finalBearing))
}
