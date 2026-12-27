package composer

import "fmt"

// MarshalEmergency answers a jet declaring an emergency (or asking for a
// straight-in): number one, cleared straight in, BRC, contact Paddles. again
// = the jet is already cleared, so the short form. brc < 0 = BRC unknown.
func (c *ATCComposer) MarshalEmergency(callsign string, brc float64, again bool) string {
	if again {
		return fmt.Sprintf("%s, %s, roger, cleared straight in, contact paddles.", callsign, c.towerCallsign)
	}
	if brc < 0 {
		return fmt.Sprintf("%s, %s, roger your emergency, you are number one, cleared straight in, contact paddles.", callsign, c.towerCallsign)
	}
	return fmt.Sprintf("%s, %s, roger your emergency, you are number one, cleared straight in, BRC %s, contact paddles.", callsign, c.towerCallsign, brcSpeech(brc))
}

// MarshalEmergencyCancel acknowledges a cancelled emergency.
func (c *ATCComposer) MarshalEmergencyCancel(callsign string) string {
	return fmt.Sprintf("%s, %s, copy, emergency cancelled.", callsign, c.towerCallsign)
}

// MarshalEmergencyHoldAll follows the emergency jet's clearance in the same
// transmission: everybody in the stack holds.
func (c *ATCComposer) MarshalEmergencyHoldAll() string {
	return " Break, all aircraft in the stack, hold, emergency aircraft inbound, stand by for Charlie."
}

// MarshalEmergencyHold holds a jet that reports established or commencing while
// an emergency aircraft is on its way in. angels 0 = no slot known.
func (c *ATCComposer) MarshalEmergencyHold(callsign string, angels int, commencing bool) string {
	word := "roger"
	if commencing {
		word = "negative"
	}
	at := ""
	if angels > 0 {
		at = " at angels " + numberWord(angels)
	}
	return fmt.Sprintf("%s, %s, %s, hold%s, emergency aircraft inbound, stand by for Charlie.", callsign, c.towerCallsign, word, at)
}
