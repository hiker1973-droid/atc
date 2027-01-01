package controller

import (
	"testing"

	"github.com/paulmach/orb"
)

// A player's heading comes from their own group's route, and only then.
func TestPlayerDepartureHeading(t *testing.T) {
	c, _ := lineController(t)
	c.MarkPlayer("Raider 302")
	taxiTo(c, "Raider 302", "FA-18C_hornet", "Air+FixedWing", 0, -1.5)
	if h := c.playerDepartureHeading("Raider 302"); h != 0 {
		t.Errorf("no route: heading %d", h)
	}
	ct := c.allPositions["Raider 302"]
	c.SetAIRoutes(map[string]AIRoute{"group RAIDER 1": {To: orb.Point{ct.Lon + 1, ct.Lat}}})
	if h := c.playerDepartureHeading("Raider 302"); h != 0 {
		t.Errorf("group not known: heading %d", h)
	}
	c.SetPlayerRoute("Raider 302", "group RAIDER 1")
	east := c.headingTo(orb.Point{0, 0}, orb.Point{1, 0})
	if h := c.playerDepartureHeading("Raider 302"); h != east {
		t.Errorf("heading %d, want %d", h, east)
	}
	if h := c.playerDepartureHeading("Raider 999"); h != 0 {
		t.Errorf("unseen jet: heading %d", h)
	}
}
