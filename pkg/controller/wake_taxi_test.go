package controller

import (
	"context"
	"strings"
	"testing"
	"time"
)

const testAir = "Air+FixedWing"

func heavyAt(c *ATCController, typ string, north, agl float64) {
	lon, lat := offsetNm(north, 0)
	c.UpdateAnyPosition("SHELL 1-1", typ, testAir, lon, lat, testFieldElevFt+agl, 0, 0, 0)
}

func TestWakeCaution(t *testing.T) {
	for name, x := range map[string]struct {
		typ        string
		north, agl float64
		age        time.Duration
		want       string
	}{
		"just departed":    {"KC135MPRS", 1, 400, 0, "caution wake turbulence, heavy KC-135 ahead, "},
		"no short name":    {"Tu-95MS", 1, 400, 0, "caution wake turbulence, heavy ahead, "},
		"four minutes on":  {"KC-135", 1, 400, 4 * time.Minute, ""},
		"still parked":     {"KC-135", 0.5, 6, 0, ""},
		"passing high":     {"KC-135", 1, 9000, 0, ""},
		"far off":          {"KC-135", 8, 900, 0, ""},
		"not a heavy":      {"F-15C", 1, 400, 0, ""},
		"Hercules":         {"C-130", 1, 400, 0, ""},
		"Viggen is no A-5": {"AJS37", 1, 400, 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			c, sent := lineController(t)
			heavyAt(c, x.typ, x.north, x.agl)
			if !c.wake.at.IsZero() {
				c.wake.at = c.wake.at.Add(-x.age)
			}
			c.UpdateAnyPosition("SHELL 1-1", x.typ, testAir, 0, 0, 20000, 0, 0, 0) // gone on its way
			r := ParseIntent("Test Tower, Raider 302, on final runway 27, gear down", "Test Tower")
			if r == nil {
				t.Fatal("call not understood")
			}
			land := c.landingClearance(r, nil)
			c.HandleRequest(context.Background(), ParseIntent("Test Tower, Raider 303, ready for departure", "Test Tower"))
			takeoff := strings.Join(*sent, " ")
			for _, got := range []string{land, takeoff} {
				if !strings.Contains(got, "cleared") && !strings.Contains(got, "clear for") {
					t.Fatalf("no clearance in %q", got)
				}
				if strings.Contains(got, "wake") != (x.want != "") || !strings.Contains(got, x.want) {
					t.Errorf("want %q in %q", x.want, got)
				}
			}
			if x.want != "" && strings.Contains(c.withWake("Shell 1-1", "Shell 1-1, runway 27, cleared to land."), "wake") {
				t.Error("the heavy was warned of its own wake")
			}
		})
	}
}

func TestShortTaxiCall(t *testing.T) {
	setup := func(north, agl float64) *ATCController {
		c, _ := lineController(t)
		c.MarkPlayer("Raider 302")
		lon, lat := offsetNm(north, 0)
		c.UpdateAnyPosition("Raider 302", "FA-18C_hornet", testAir, lon, lat, testFieldElevFt+agl, 0, 0, 0)
		return c
	}
	for said, want := range map[string]bool{
		"Request taxi.": true, "Requesting taxi.": true, "Ready to taxi.": true, "Ready for taxi": true, "Raider 302, request taxi.": true,
		"302, request taxi": true, "Request taxi to runway 27.": true, "Request taxi to the active.": true, "Request taxi to parking": true,
		"Bodo Tower, request taxi.": false, "Raider 303, request taxi.": false, "Hahn Tower, Raider 302, request taxi.": false,
		"Two, are you ready to taxi with me": false, "Taxi.": false, "Request picture.": false, "Deckboss, request taxi.": false, "": false,
	} {
		r := setup(0.3, 6).UnaddressedTaxi(said, "Test Tower", "radio1", "Raider 302")
		if (r != nil) != want {
			t.Errorf("%q answered %v, want %v", said, r != nil, want)
		} else if r != nil && (r.Callsign != "Raider 302" || r.Type != RequestTaxiClear || r.Origin != "radio1") {
			t.Errorf("%q: %+v", said, r)
		}
	}
	if setup(0.3, 2000).UnaddressedTaxi("Request taxi.", "Test Tower", "radio1", "Raider 302") != nil {
		t.Error("answered a jet in the air")
	}
	if setup(40, 6).UnaddressedTaxi("Request taxi.", "Test Tower", "radio1", "Raider 302") != nil {
		t.Error("answered a jet at another field")
	}
	c := setup(0.3, 6)
	if c.UnaddressedTaxi("Request taxi.", "Test Tower", "radio1", "") != nil {
		t.Error("answered a radio nobody knows")
	}
	if c.UnaddressedTaxi("Request taxi.", "Test Tower", "radio2", "Venom 11") != nil {
		t.Error("answered a radio name Tacview does not show here")
	}
}
