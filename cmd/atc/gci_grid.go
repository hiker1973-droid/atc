package main

import (
	"strings"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/vsfg7/atc/pkg/gci/encyclopedia/terrains"
	"github.com/vsfg7/atc/pkg/gci/spatial"
	"github.com/vsfg7/atc/pkg/gci/spatial/projections"
)

// mapGrid is DCS's own flat map for a --map name, nil when it is not known.
// DCS bearings, the jet's included, are off this grid less the magnetic
// variation (see magBearing in command_tasking.go), not off true north.
func mapGrid(name string) projections.Projection {
	want := ""
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "ca", "caucasus", "blacksea", "black-sea", "black sea":
		want = terrains.Caucasus
	case "germany", "de", "coldwargermany", "cold-war-germany", "cwg":
		want = terrains.ColdWarGermany
	case "iraq", "iq", "or":
		want = terrains.Iraq
	case "syria", "sy", "easternmed", "eastern-med", "eastern med", "emed":
		want = terrains.Syria
	case "kola", "ko", "kolapeninsula", "kola-peninsula", "arctic", "kola-foothold", "kolafoothold", "kola-fh", "kolafh":
		want = terrains.Kola
	case "pg", "persiangulf", "persian-gulf", "persian gulf", "uae":
		want = terrains.PersianGulf
	}
	for _, t := range terrains.All {
		if t.Name == want {
			return t.Projection()
		}
	}
	return nil
}

// mapOfField is the --map name a field belongs to, "" when it is in none. The
// tower, Marshal, Deckboss and Paddles start files give --airfield and no
// --map, which then reads "pg" everywhere.
func mapOfField(af *airfield.Airfield) string {
	for _, m := range []string{"pg", "caucasus", "germany", "iraq", "syria", "kola", "kola-foothold"} {
		for _, f := range airfield.FieldsForMap(m) {
			if f.ICAO == af.ICAO {
				return m
			}
		}
	}
	return ""
}

// gridBearing is the map-grid bearing from a to b, or brgTrue on an unknown map.
func gridBearing(mapName string, a, b orb.Point, brgTrue float64) float64 {
	if p := mapGrid(mapName); p != nil {
		return spatial.TrueBearing(a, b, spatial.WithProjection(p)).Degrees()
	}
	return brgTrue
}

// jetBearing is the bearing from a to b as the jet shows it on this map: off
// the map grid, less the variation. Every spoken Command bearing uses it.
func jetBearing(a, b orb.Point, magVar float64) float64 {
	return toMagnetic(gridBearing(flagMap, a, b, initialBearing(a, b)), magVar)
}
