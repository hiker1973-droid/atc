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
// for the same object, from Tacview recordings of our missions
// (Syria and Iraq: from the beacons.lua of the map itself).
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
	if len(byMap) != 6 {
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

// Every bearing Command speaks is off the map grid. Two degrees of longitude
// due east is 9 to 10 degrees from the true-north figure on Kola.
func TestCommandBearingsOnTheGrid(t *testing.T) {
	old := flagMap
	t.Cleanup(func() { flagMap = old })
	flagMap = "kola"
	noVar := func(orb.Point) float64 { return 0 }
	bull, me, tk := orb.Point{30, 68}, orb.Point{32, 68}, orb.Point{34, 68}
	store := newTacviewPositions()
	feedACMI(newMiniTacviewParser(store),
		"0,ReferenceLongitude=0,ReferenceLatitude=0",
		"b1,T=30|68|0,Type=Navaid+Static+Bullseye,Coalition=Allies",
		"a1,T=32|68|6000,Type=Air+FixedWing,Name=FA-18C_hornet,Pilot=Raider 11 | Jedi,Coalition=Allies",
		"k1,T=34|68|7315.2,Type=Air+FixedWing,Name=KC135MPRS,Pilot=Texaco11,Coalition=Allies")
	grid := func(a, b orb.Point) string {
		x, y := mapGrid("kola").ToProjected(a), mapGrid("kola").ToProjected(b)
		brg := math.Mod(math.Atan2(y[0]-x[0], y[1]-x[1])*180/math.Pi+360, 360)
		if off := math.Abs(math.Remainder(brg-initialBearing(a, b), 360)); off < 5 {
			t.Fatalf("grid and true are only %.1f apart, the test proves nothing", off)
		}
		return spokenBearing(brg)
	}
	area := rangeArea{Letter: "A", Word: "Alpha", Where: "the field", What: "trucks", Pos: tk}
	r, _ := newTestAreaBoard(nil)
	r.areas = []rangeArea{area}
	pic := &fakePicture{pos: me, have: true}
	for name, c := range map[string]struct{ got, want string }{
		"bullseye": {commandPositionResponse("Command, Raider 11, say bullseye", "Raider 11", "C", store, noVar), grid(bull, me)},
		"radar":    {commandPositionResponse("Command, Raider 11, radar check", "Raider 11", "C", store, noVar), grid(bull, me)},
		"tanker":   {commandPositionResponse("Command, Raider 11, request tanker", "Raider 11", "C", store, noVar), grid(me, tk)},
		"bingo":    {commandBrevityResponse("Command, Raider 11, bingo, RTB", "Raider 11", "C", store, noVar), grid(me, tk)},
		"area":     {r.Response("Command, Raider 11, proceeding to Alpha", "Raider 11", "C", pic, noVar), grid(me, tk)},
	} {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("%s: %q, want %s", name, c.got, c.want)
		}
	}
	red := orb.Point{30.5, 68}
	for _, off := range []float64{-20, 20} { // inside the 25 allowed, both sides
		if _, ok := pickTarget([]tacviewContact{{ID: "r", Type: "Air+FixedWing", Color: "Red", AltFt: 20000, Pos: red, Seen: time.Now()}},
			bull, math.Mod(jetBearing(bull, red, 0)+off+360, 360), 0, time.Now()); !ok {
			t.Errorf("guard missed an aircraft %.0f degrees from the bearing given", off)
		}
	}
	// Command and Darkstar give the Ramstein raid the same bullseye, give or
	// take the degree or two between a field's variation and the mission's.
	flagMap = "germany"
	gBull, raid := orb.Point{9.949948, 50.649996}, orb.Point{12.11510, 51.03433}
	got := jetBearing(gBull, raid, nearestFieldMagVar(gBull))
	t.Logf("Command says %03.0f for the raid, Darkstar 081", got)
	if math.Abs(got-81) > 2.5 {
		t.Errorf("Command puts the raid at %.1f, Darkstar at 081", got)
	}
}

// A tower or Marshal start file has no --map: the field says which map it is.
func TestMapOfField(t *testing.T) {
	for icao, want := range map[string]string{"OMDM": "pg", "UGSB": "caucasus", "ETAR": "germany", "ORBI": "iraq",
		"LCRA": "syria", "ENBO": "kola", "ENAN": "kola-foothold", "EFRO": "kola"} {
		af := airfield.ByICAO(icao)
		if af == nil {
			t.Fatalf("no %s", icao)
		}
		m := mapOfField(af)
		if m != want && !(mapGrid(m) != nil && mapGrid(m).ToProjected(af.Center) == mapGrid(want).ToProjected(af.Center)) {
			t.Errorf("%s is on %q, want %q", icao, m, want)
		}
	}
	if m := mapOfField(&airfield.Airfield{ICAO: "XXXX"}); m != "" {
		t.Errorf("unknown field on %q", m)
	}
}
