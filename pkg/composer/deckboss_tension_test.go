package composer

import (
	"strings"
	"testing"
)

// Operator 2026-12-14: every under-tension ack (either pick) tells the pilot
// "roll it out and spin it up, shooter's discretion" after their callsign.
func TestDeckbossUnderTensionRollItOut(t *testing.T) {
	c := NewATCComposer("Deckboss")
	for i := 0; i < 50; i++ {
		got := c.DeckbossUnderTension("Raider 302", 2)
		if !strings.HasPrefix(got, "Raider 302, Deckboss, ") ||
			!strings.HasSuffix(got, ", roll it out and spin it up, shooter's discretion.") {
			t.Fatalf("under-tension ack = %q", got)
		}
	}
}
