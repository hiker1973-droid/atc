package composer

import (
	"strings"
	"testing"
)

// The cat clearance names the departure case (operator 2026-12-20).
func TestDeckbossCatAssignmentCase(t *testing.T) {
	c := NewATCComposer("Deckboss")
	for i := 0; i < 20; i++ {
		if s := c.DeckbossCatAssignment("Raider 302", 2, 3); !strings.HasSuffix(s, ", case three departure.") || !strings.Contains(s, "cat two") {
			t.Fatalf("case III: %q", s)
		}
		if s := c.DeckbossCatAssignment("Raider 302", 1, 0); strings.Contains(s, "case") || !strings.HasSuffix(s, ".") {
			t.Fatalf("case unknown: %q", s)
		}
		if s := c.DeckbossCatClear(4, 1); !strings.HasSuffix(s, ", case one departure.") {
			t.Fatalf("cat clear: %q", s)
		}
	}
}
