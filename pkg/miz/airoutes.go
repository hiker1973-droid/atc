package miz

import (
	"archive/zip"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/gci/encyclopedia/terrains"
)

// Departure is where a group goes first after takeoff.
type Departure struct {
	To    orb.Point // longitude, latitude
	AltFt float64   // planned there, MSL
}

// GroupKey is a group's key in ReadDepartures: Tacview names a player's jet
// after the pilot, so players are found by group.
func GroupKey(group string) string { return "group " + group }

// A first leg shorter than this is a pattern at the field, not a departure.
const departureLegNm = 5.0

// ReadDepartures gives each aircraft in the mission, by unit name, and each
// group, by GroupKey, the first route point well away from where it starts. Aircraft that stay near their
// start are left out.
func ReadDepartures(mizPath string) (map[string]Departure, error) {
	zr, err := zip.OpenReader(mizPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "mission" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		m, err := parseLuaTable(string(b))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", filepath.Base(mizPath), err)
		}
		return departures(m)
	}
	return nil, fmt.Errorf("%s has no mission in it", filepath.Base(mizPath))
}

func departures(m map[string]any) (map[string]Departure, error) {
	theatre := strOf(m, "theatre")
	for _, t := range terrains.All {
		if !strings.EqualFold(t.Name, theatre) {
			continue
		}
		proj := t.Projection()
		out := map[string]Departure{}
		for _, side := range []string{"blue", "red", "neutrals"} {
			for _, c := range items(tbl(m, "coalition", side, "country")) {
				for _, g := range items(tbl(c, "plane", "group")) {
					pts := items(tbl(g, "route", "points"))
					if len(pts) < 2 {
						continue
					}
					at := func(i int) (x, y, altFt float64) {
						w, _ := pts[i].(map[string]any)
						return numOf(w, "x"), numOf(w, "y"), numOf(w, "alt") * feetPerM
					}
					x0, y0, _ := at(0)
					for i := 1; i < len(pts); i++ {
						x, y, alt := at(i)
						if _, nm := bearingDist(x0, y0, x, y); nm < departureLegNm {
							continue
						}
						d := Departure{To: proj.ToWGS84(orb.Point{y, x}), AltFt: alt} // x is north, y east
						gm, _ := g.(map[string]any)
						out[GroupKey(strOf(gm, "name"))] = d
						for _, u := range items(tbl(g, "units")) {
							um, _ := u.(map[string]any)
							out[strOf(um, "name")] = d
						}
						break
					}
				}
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("no map projection for theatre %q", theatre)
}
