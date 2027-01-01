package controller

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Bodo 2027-01-01 13:04:00: the promise to call airborne is not the call.
func TestAirbornePromise(t *testing.T) {
	for said, want := range map[string]RequestType{
		"Bodo Tower, Raider 302, departing runway 25, will report airborne.":            RequestReadback,
		"Bodo Tower, Raider 302, cleared for takeoff runway 25, will report airborne.":  RequestReadback,
		"Bodo Tower, Raider 302, cleared for takeoff, we'll report airborne when clear": RequestReadback,
		"Bodo Tower, Raider 302, rolling, will call airborne.":                          RequestReadback,
		"Bodo Tower, Raider 302, wilco, report airborne.":                               RequestReadback,
		"Bodo Tower, Raider 302, airborne, clear active 25.":                            RequestClearTraffic,
		"Bodo Tower, Raider 302, reporting airborne.":                                   RequestClearTraffic,
		"Bodo Tower, Raider 302, airborne, will report airborne at seven.":              RequestClearTraffic,
		"Bodo Tower, Raider 302, wheels up.":                                            RequestClearTraffic,
		"Bodo Tower, Raider 302, holding short runway 25, will report airborne.":        RequestHoldingShort,
		"Bodo Tower, Raider 302, ready for takeoff, will report airborne.":              RequestTakeoffClear,
		"Bodo Tower, Raider 302, will report three mile final.":                         ParseIntent("Bodo Tower, Raider 302, three mile final.", "Bodo Tower").Type,
	} {
		if got := ParseIntent(said, "Bodo Tower").Type; got != want {
			t.Errorf("%q: type %d, want %d", said, got, want)
		}
	}
}

func TestHeadingWaitsForAirborne(t *testing.T) {
	for _, agl := range []float64{6, 600} {
		c, sent := lineController(t)
		say := func(text string) { c.HandleRequest(context.Background(), ParseIntent(text, "Test Tower")) }
		taxiTo(c, "Raider 302", "FA-18C_hornet", testAir, 0.06, 0)
		p := c.airfieldState.GetOrCreate("Raider 302")
		c.airfieldState.EnqueueDeparture(p)
		p.TakeoffCleared = true
		lon, lat := offsetNm(0, -0.3)
		c.UpdateAnyPosition("Raider 302", "FA-18C_hornet", testAir, lon, lat, testFieldElevFt+agl, 0, 0, 0)
		say("Test Tower, Raider 302, departing runway 27")
		if want := int(agl / 600); len(*sent) != want {
			t.Fatalf("agl %.0f: %q", agl, *sent)
		}
		if agl > 100 {
			continue
		}
		say("Test Tower, Raider 302, airborne, clear active 27")
		if len(*sent) != 1 || !strings.Contains((*sent)[0], "angels") {
			t.Fatalf("airborne call: %q", *sent)
		}
	}
}

func TestAIWaitsItsTurn(t *testing.T) {
	ready := func(c *ATCController) string {
		var out []string
		for _, a := range c.PollAICalls(time.Now()) {
			if a.Kind == AIReady {
				out = append(out, a.Callsign)
			}
		}
		return strings.Join(out, " ")
	}
	setup := func() *ATCController {
		c, _ := lineController(t)
		c.MarkPlayer("Raider 302")
		taxiTo(c, "Raider 302", "FA-18C_hornet", testAir, 0.08, 0)
		return c
	}
	hold := func(c *ATCController) {
		p := c.airfieldState.GetOrCreate("Raider 302")
		p.HoldingShort = true
		c.airfieldState.EnqueueDeparture(p)
	}

	// Player held: the one behind him waits, the one ahead of him goes.
	c := setup()
	hold(c)
	taxiTo(c, "HAMMER 2-1", "A-6E", testAir, 0.12, 0)
	if got := ready(c); got != "" {
		t.Errorf("cleared behind a held player: %q", got)
	}
	if c.AIReadyStillOK("HAMMER 2-1") {
		t.Error("still OK behind a held player")
	}
	taxiTo(c, "VENOM 1-1", "F-16C_50", testAir, 0.05, 0)
	if got := ready(c); got != "VENOM 1-1" {
		t.Errorf("the flight ahead of the player: %q", got)
	}

	// A cleared four-ship: the next flight waits for its last jet to roll.
	c = setup()
	for cs, n := range map[string]float64{"VENOM 1-1": 0.05, "VENOM 1-2": 0.1} {
		taxiTo(c, cs, "F-16C_50", testAir, n, 0)
	}
	if got := ready(c); got != "VENOM 1-1" {
		t.Fatalf("got %q", got)
	}
	taxiTo(c, "HAWG 3-1", "A-10C_2", testAir, 0.12, 0)
	if got := ready(c); got != "" {
		t.Errorf("two flights cleared at once: %q", got)
	}
	lon, lat := offsetNm(0, -1)
	c.UpdateAnyPosition("VENOM 1-1", "F-16C_50", testAir, lon, lat, testFieldElevFt+400, 0, 0, 0)
	if got := ready(c); got != "" {
		t.Errorf("wingman still at the hold: %q", got)
	}
	taxiTo(c, "VENOM 1-2", "F-16C_50", testAir, 0, -0.5)
	if got := ready(c); got != "HAWG 3-1" {
		t.Errorf("after the last jet rolled: %q", got)
	}

	// A cleared jet that breaks down does not hold the others for ever.
	c = setup()
	taxiTo(c, "VENOM 1-1", "F-16C_50", testAir, 0.05, 0)
	ready(c)
	taxiTo(c, "HAWG 3-1", "A-10C_2", testAir, 0.12, 0)
	c.allPositions["VENOM 1-1"].MovedAt = time.Now().Add(-lineIdle - time.Minute)
	if got := ready(c); got != "HAWG 3-1" {
		t.Errorf("behind a stuck jet: %q", got)
	}
}
