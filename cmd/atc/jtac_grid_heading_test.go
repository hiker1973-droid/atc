package main

import (
	"math"
	"testing"
)

// The run-in on every Caucasus target is the IP-to-target bearing as the jet's HSI shows it: map grid minus
// variation (operator 2026-12-23, Senaki 088/268). Until then the tables held true minus variation, 6-7 high,
// while the jets' Tacview headings were already on the grid.
func TestCaucasusRunInsAreGridMagnetic(t *testing.T) {
	for _, tg := range append(append([]taskingTarget{}, caucasusTaskingTargets...), casTICTargets...) {
		brg, _ := bearingRangeFromRef(tg.IPPos, tg.TgtPos[0], tg.TgtPos[1])
		if tg.Conv < 5 || tg.Conv > 8 {
			t.Errorf("target %d: convergence %.2f", tg.Number, tg.Conv)
		}
		if d := angleDiff(tg.magBearing(brg), float64(tg.RunIn)); d > 1.2 {
			t.Errorf("target %d %s: run-in %03d, IP to target bears %05.1f", tg.Number, tg.Name, tg.RunIn, tg.magBearing(brg))
		}
		if !inWindow(float64(tg.RunIn), float64(tg.FAHLow), float64(tg.FAHHigh), 0) {
			t.Errorf("target %d %s: run-in %03d outside %03d-%03d", tg.Number, tg.Name, tg.RunIn, tg.FAHLow, tg.FAHHigh)
		}
	}
}

func TestGridBearingWraps(t *testing.T) {
	tg := taskingTarget{MagVar: 7, Conv: 6}
	if g, m := tg.gridBearing(3), tg.magBearing(3); math.Abs(g-357) > 1e-9 || math.Abs(m-350) > 1e-9 {
		t.Errorf("got %v %v, want 357 350", g, m)
	}
}
