package controller

import (
	"testing"
	"time"
)

// Kola v1.7: AI flights RAIDER 3 and RAIDER 4 share the players' name and type.
func TestAIRaidersAreNotPlayers(t *testing.T) {
	c, _ := lineController(t)
	for _, cs := range []string{"RAIDER 3-1", "RAIDER 3-2", "RAIDER 4-1", "RAIDER 4-2"} {
		lon, lat := offsetNm(0.3, 0.1)
		c.UpdateAnyPosition(cs, "FA-18C_hornet", testAir, lon, lat, testFieldElevFt+6, 0, 0, 0)
	}
	if ct := c.lookupContact("Raider 302"); ct != nil {
		t.Errorf("Raider 302 is read as %s", ct.Callsign)
	}
	if len(c.players) != 0 {
		t.Errorf("players: %v", c.players)
	}
	if c.PollAICalls(time.Now()); !c.aiAudienceSince.IsZero() {
		t.Error("an AI Raider counts as somebody listening")
	}
	c.MarkPlayer("Raider 302")
	lon, lat := offsetNm(0.3, 0)
	c.UpdateAnyPosition("Raider 302", "FA-18C_hornet", testAir, lon, lat, testFieldElevFt+6, 0, 0, 0)
	if ct := c.lookupContact("Raider 302"); ct == nil || ct.Callsign != "Raider 302" {
		t.Errorf("Raider 302 not found: %+v", ct)
	}
	c.PollAICalls(time.Now())
	for _, f := range []string{"RAIDER 3", "RAIDER 4"} {
		if a := c.aiFlights[f]; a == nil || a.size != 2 {
			t.Errorf("%s is not an AI flight of two: %+v", f, a)
		}
	}
	if len(c.aiFlights) != 2 {
		t.Errorf("AI flights: %v", c.aiFlights)
	}
	if s, fl := spokenLineCallsign("RAIDER 3-1"); s != "Raider three one" || fl != "RAIDER 3" {
		t.Errorf("%q %q", s, fl)
	}
}
