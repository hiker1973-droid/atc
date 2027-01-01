package composer

import (
	"regexp"
	"testing"
)

func TestSpokenTurn(t *testing.T) {
	for _, x := range []struct {
		heading   int
		rwy, want string
	}{{0, "27", ""}, {60, "27", "turn heading zero six zero"}, {360, "27", "turn heading three six zero"}, {280, "27", "fly runway heading"}, {360, "01L", "fly runway heading"}, {90, "", "turn heading zero niner zero"}} {
		if got := SpokenTurn(x.heading, x.rwy); got != x.want {
			t.Errorf("%d from %s: %q, want %q", x.heading, x.rwy, got, x.want)
		}
	}
	c := &ATCComposer{towerCallsign: "Ramstein Tower", expectHandoff: true}
	want := regexp.MustCompile(`^Raider 302, Ramstein Tower, turn heading zero seven zero, (climb|proceed) to angels (five|six), expect handoff at seven miles\.$`)
	for range 30 {
		if got := c.DepartureReleaseTurn("Raider 302", 7, 70, "27"); !want.MatchString(got) {
			t.Fatalf("got %q", got)
		}
	}
}
