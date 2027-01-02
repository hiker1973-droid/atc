package controller

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
)

// sixTower is Bodo with Raider 302 on the ground at the 25 hold.
func sixTower(t *testing.T) (*ATCController, *[]string) {
	t.Helper()
	c := NewATCController("Bodo Tower", airfield.ENBO)
	c.airfieldState.ActiveRunway = "25"
	c.departureLine = true
	sent := &[]string{}
	c.SetTransmitFn(func(_ context.Context, s string) { *sent = append(*sent, s) })
	c.MarkPlayer("Raider 302")
	c.UpdateAnyPosition("Raider 302", "FA-18C_hornet", "Air+FixedWing", 14.39732, 67.27087, 49, 0, 0, 0)
	return c, sent
}

func say(c *ATCController, origin, text string) {
	req := ParseIntent(text, "Bodo Tower")
	req.Origin = origin
	c.HandleRequest(context.Background(), req)
}

func TestFirstAtTheHoldIsFirstInTheQueue(t *testing.T) {
	c, _ := sixTower(t)
	s := c.airfieldState
	a, b, d := s.GetOrCreate("Raider 303"), s.GetOrCreate("Raider 302"), s.GetOrCreate("Raider 304")
	s.EnqueueDeparture(a)
	s.EnqueueDeparture(b)
	s.EnqueueDeparture(d)
	s.MarkHoldingShort(b)
	s.MarkHoldingShort(d)
	s.MarkHoldingShort(b) // a second call keeps its place
	for i, cs := range []string{"Raider 302", "Raider 304", "Raider 303"} {
		if got := s.DeparturePosition(cs); got != i+1 {
			t.Errorf("%s is number %d, want %d", cs, got, i+1)
		}
	}
}

func TestUnclearedDepartingCallGetsNoHeadingOnTheGround(t *testing.T) {
	c, sent := sixTower(t)
	say(c, "a", "Bodo Tower, Raider 302, request taxi.")
	*sent = nil
	say(c, "a", "Bodo Tower, Raider 302, departing runway 25.")
	for _, s := range *sent {
		if strings.Contains(s, "angels") || strings.Contains(s, "heading") {
			t.Errorf("heading on the ground: %q", s)
		}
	}
}

func TestSecondAirborneCallGetsTheSameAngels(t *testing.T) {
	for i := 0; i < 20; i++ { // angels are picked at random
		c, sent := sixTower(t)
		c.UpdateAnyPosition("Raider 302", "FA-18C_hornet", "Air+FixedWing", 14.35, 67.268, 900, 0, 0, 0)
		say(c, "a", "Bodo Tower, Raider 302, airborne.")
		say(c, "a", "Bodo Tower, Raider 302, airborne.")
		if n := len(*sent); n != 2 || (*sent)[0] != (*sent)[1] {
			t.Fatalf("want the same words twice, got %q", *sent)
		}
	}
}

func TestBareCallsignAfterATowerCall(t *testing.T) {
	c, sent := sixTower(t)
	say(c, "a", "Bodo Tower, Raider 302, request taxi.")
	n := len(*sent)
	for _, x := range []string{"Bodo Tower, 302.", "Bodo Tower, Raider 302."} {
		say(c, "a", x)
		if len(*sent) != n {
			t.Errorf("%q answered with %q, want silence", x, (*sent)[n:])
			n = len(*sent)
		}
	}
	c.lastTxMu.Lock()
	for k, v := range c.lastTx {
		v.at = time.Now().Add(-5 * time.Minute)
		c.lastTx[k] = v
	}
	c.lastTxMu.Unlock()
	say(c, "a", "Bodo Tower, Raider 302.")
	if len(*sent) == n {
		t.Error("with nothing said lately the call is a new one and must be answered")
	}
}

func TestFlightOfTwoByNumbersHoldsBehindTheLine(t *testing.T) {
	c, sent := sixTower(t)
	c.UpdateAnyPosition("DODGE 2-4", "A6E", "Air+FixedWing", 14.39820, 67.27190, 49, 0, 0, 0)
	c.UpdateAnyPosition("DODGE 2-4", "A6E", "Air+FixedWing", 14.39662, 67.27182, 49, 0, 0, 0)
	say(c, "new", "Bodo Tower, flight of two F-18s, 302 and 305, holding short runway 25.")
	if len(*sent) != 1 || !strings.Contains((*sent)[0], "Raider 302") || !strings.Contains((*sent)[0], "Dodge two four") {
		t.Errorf("want Raider 302 held behind Dodge two four, got %q", *sent)
	}
}
