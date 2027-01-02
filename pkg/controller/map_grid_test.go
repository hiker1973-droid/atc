package controller

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/airfield"
)

// The radar check, Marshal's fix and a departure heading are all off the map
// grid less the variation; Marshal's fix is on the same north as the BRC.
func TestBearingsOffTheMapGrid(t *testing.T) {
	c := NewATCController("Test", &airfield.Airfield{MagVar: 5})
	c.UpdateAnyPosition("CVN-72", "CVN_72", "Sea+Watercraft+AircraftCarrier", 12.0, 67.0, 60, 20, 100, 0)
	c.UpdateAnyPosition("Raider 302", "FA-18C_hornet", "Air+FixedWing", 13.0, 67.0, 8000, 300, 270, 0)
	ship, jet := orb.Point{12, 67}, orb.Point{13, 67}
	trueBrg := bearingDegFromTo(ship, jet)
	check := func(grid float64) {
		t.Helper()
		if _, _, b, ok := c.LookupCallerRelativeToCarrier("Raider 302"); !ok || math.Abs(float64(b)-grid) > 0.51 {
			t.Errorf("fix %d (found %v), want %.1f", b, ok, grid)
		}
		if _, _, b, ok := c.CallerCarrierFix("Raider 302"); !ok || math.Abs(b-grid) > 1e-6 {
			t.Errorf("track %.2f (found %v), want %.1f", b, ok, grid)
		}
		if got, want := c.headingTo(ship, jet), int(math.Round((grid-5)/10))*10; got != want {
			t.Errorf("departure heading %d, want %d", got, want)
		}
	}
	check(trueBrg)
	c.SetMapGrid(func(a, b orb.Point) float64 { return math.Mod(bearingDegFromTo(a, b)+9, 360) })
	check(trueBrg + 9)
}

func TestTowerRadarCheckBearing(t *testing.T) {
	c, sent := lineController(t)
	c.airfieldState.Airfield.MagVar = 5
	c.SetMapGrid(func(a, b orb.Point) float64 { return 84 })
	lon, lat := offsetNm(0, 20)
	c.UpdateAnyPosition("Raider 302", "FA-18C_hornet", "Air+FixedWing", lon, lat, 8000, 300, 270, 0)
	*sent = nil
	c.HandleRequest(context.Background(), ParseIntent("Test Tower, Raider 302, radar check", "Test Tower"))
	got := strings.Join(*sent, " | ")
	if !strings.Contains(got, "zero seven niner") && !strings.Contains(got, "zero seven nine") {
		t.Errorf("radar check %q, want 079", got)
	}
}
