package main

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/martinlindhe/unit"
	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/vsfg7/atc/pkg/gci/bearings"
	"github.com/vsfg7/atc/pkg/gci/spatial"
)

// testdata/map_grid.txt: longitude, latitude and DCS's own map east and north
// for the same object, from Tacview recordings of our missions.
func TestMapGridMatchesDCS(t *testing.T) {
	b, err := os.ReadFile("testdata/map_grid.txt")
	if err != nil {
		t.Fatal(err)
	}
	type pt struct{ ll, xy orb.Point }
	byMap := map[string][]pt{}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m string
		var p pt
		if _, err := fmt.Sscan(l, &m, &p.ll[0], &p.ll[1], &p.xy[0], &p.xy[1]); err != nil {
			t.Fatal(err)
		}
		byMap[m] = append(byMap[m], p)
	}
	if len(byMap) != 3 {
		t.Fatalf("%d maps", len(byMap))
	}
	for m, ps := range byMap {
		grid := mapGrid(m)
		worst, apart := 0.0, 0.0
		for _, p := range ps {
			if got := grid.ToProjected(p.ll); math.Hypot(got[0]-p.xy[0], got[1]-p.xy[1]) > 30 {
				t.Errorf("%s: %v is %v on the map, want %v", m, p.ll, got, p.xy)
			}
			for _, q := range ps {
				if math.Hypot(q.xy[0]-p.xy[0], q.xy[1]-p.xy[1]) < 20000 {
					continue
				}
				dcs := math.Atan2(q.xy[0]-p.xy[0], q.xy[1]-p.xy[1]) * 180 / math.Pi
				off := func(brg float64) float64 { return math.Abs(math.Remainder(brg-dcs, 360)) }
				worst = max(worst, off(gridBearing(m, p.ll, q.ll, 0)))
				apart = max(apart, off(initialBearing(p.ll, q.ll)))
			}
		}
		t.Logf("%s: %d points, grid bearings within %.3f deg of DCS, true north up to %.1f off", m, len(ps), worst, apart)
		if worst > 0.1 {
			t.Errorf("%s: %.2f deg off DCS", m, worst)
		}
	}
}

// The Ramstein raid appears at 081/86 in the mission's own text. Darkstar said
// about 072. Every call goes through these functions, with or without an option.
func TestGCIUsesTheGrid(t *testing.T) {
	t.Cleanup(func() { spatial.Default = nil })
	spatial.Default = mapGrid("germany")
	bull, raid := orb.Point{9.949948, 50.649996}, orb.Point{12.11510, 51.03433}
	dec, err := bearings.Declination(bull, time.Date(2005, 10, 20, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range [][]spatial.Option{nil, {spatial.WithProjection(nil)}} {
		if got := spatial.TrueBearing(bull, raid, o...).Magnetic(dec).RoundedDegrees(); got != 81 {
			t.Errorf("bearing %.0f", got)
		}
		if got := spatial.Distance(bull, raid, o...).NauticalMiles(); math.Round(got) != 86 {
			t.Errorf("%.1f nm", got)
		}
		back := spatial.PointAtBearingAndDistance(bull, bearings.NewMagneticBearing(81*unit.Degree).True(dec), 86*unit.NauticalMile, o...)
		if d := haversineNm(back, raid); d > 2 {
			t.Errorf("a pilot's 081/86 lands %.1f nm off the raid", d)
		}
	}
}

// Every --map a GCI or Command runs with has a grid that fits its own fields.
func TestMapGridFitsFields(t *testing.T) {
	for _, m := range []string{"pg", "caucasus", "germany", "iraq", "syria", "kola", "kola-foothold"} {
		grid := mapGrid(m)
		if grid == nil {
			t.Errorf("%s: no grid", m)
			continue
		}
		for _, f := range airfield.FieldsForMap(m) {
			if p := grid.ToProjected(f.Center); math.Abs(p[0]) > 1.3e6 || math.Abs(p[1]) > 1.3e6 {
				t.Errorf("%s: %s is at %.0f %.0f", m, f.ICAO, p[0], p[1])
			}
		}
	}
	if mapGrid("nowhere") != nil || gridBearing("nowhere", orb.Point{}, orb.Point{1, 1}, 45) != 45 {
		t.Error("an unknown map is not left on true north")
	}
}

func TestDivertBearingOnTheGrid(t *testing.T) {
	old := flagMap
	t.Cleanup(func() { flagMap = old })
	east := &airfield.Airfield{Name: "Eastfield", Center: orb.Point{43.0, 42.0}, MagVar: 7, ElevationFt: 150}
	flagMap = "caucasus" // 6.5 degrees from true north here: 083 would be wrong
	if got := divertReply("R", "D", orb.Point{42.6, 42.0}, true, []*airfield.Airfield{east}); !strings.Contains(got, "bearing zero-seven-six") {
		t.Error(got)
	}
}
