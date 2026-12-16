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
