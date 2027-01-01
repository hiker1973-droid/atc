package miz

import (
	"math"
	"testing"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/gci/encyclopedia/terrains"
)

func TestDepartures(t *testing.T) {
	// Ramstein stand and COLT 1's route in Germany v1.6: a grid bearing of 291.
	m, err := parseLuaTable(`mission = {
["theatre"]="GermanyCW",
["coalition"]={["blue"]={["country"]={[1]={["plane"]={["group"]={
 [1]={["name"]="COLT 1",["units"]={[1]={["name"]="COLT 1-1"},[2]={["name"]="COLT 1-2"}},
  ["route"]={["points"]={[1]={["x"]=-498159,["y"]=-934700,["alt"]=240},[2]={["x"]=-492187,["y"]=-950258,["alt"]=2500}}}},
 [2]={["name"]="LOCAL",["units"]={[1]={["name"]="LOCAL-1"}},
  ["route"]={["points"]={[1]={["x"]=-498159,["y"]=-934700},[2]={["x"]=-497000,["y"]=-934700}}}}
}}}}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	d, err := departures(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, local := d["LOCAL-1"]; local || len(d) != 3 || d[GroupKey("COLT 1")] != d["COLT 1-1"] {
		t.Fatalf("got %v", d)
	}
	c := d["COLT 1-2"]
	if math.Abs(c.AltFt-8202) > 1 {
		t.Errorf("altitude %.0f", c.AltFt)
	}
	// True bearing: 10.4 degrees less than the grid's here (Tacview, 2026-12-31).
	field := orb.Point{7.6003, 49.4369}
	dx := (c.To[0] - field[0]) * math.Cos(field[1]*math.Pi/180)
	if b := math.Mod(math.Atan2(dx, c.To[1]-field[1])*180/math.Pi+360, 360); math.Abs(b-280.6) > 2 {
		t.Errorf("bearing %.1f, want about 281", b)
	}
	if _, err := departures(map[string]any{"theatre": "Atlantis"}); err == nil {
		t.Error("unknown theatre accepted")
	}
}

// The inverse projection is used 13 degrees from the meridian at Ramstein,
// 7 at Bodo.
func TestProjectionAtTheFields(t *testing.T) {
	for _, tr := range terrains.All {
		for name, p := range map[string]orb.Point{terrains.ColdWarGermany: {7.6003, 49.4369}, terrains.Kola: {14.3653, 67.2692}} {
			if tr.Name != name {
				continue
			}
			pr := tr.Projection()
			if b := pr.ToWGS84(pr.ToProjected(p)); math.Abs(b[0]-p[0]) > 0.005 || math.Abs(b[1]-p[1]) > 0.005 {
				t.Errorf("%s: %v came back as %v", name, p, b)
			}
		}
	}
}
