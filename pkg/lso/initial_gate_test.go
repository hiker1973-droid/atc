package lso

import (
	"testing"
	"time"
)

// A long descending run up the wake (Wilbur's 3 mile initial, Day 2026-11-29
// 11:11) passes the groove gate geometrically. In Case I it is not a pass:
// no "call the ball", no calls, no graded wave-off. In Case III the same
// track is a straight-in and is tracked.
func flyInitial(t *testing.T, caseNo int) (calls []Call, inGroove bool) {
	t.Helper()
	p := NimitzParams()
	tr := NewTracker(p)
	if caseNo > 0 {
		tr.Case = func() int { return caseNo }
	}
	ship := Ship{Lat: 42, Lon: 41, HeadingDeg: 100, SpeedMps: 0}
	t0 := time.Date(2026, 11, 29, 18, 10, 0, 0, time.UTC)
	for i := 0; ; i++ {
		astern := 9000 - float64(i)*14 // 70 m/s, 0.2 s samples
		if astern < 1000 {
			break
		}
		lat, lon, alt := world(p, ship, astern, 0, 150+astern*0.0333)
		if c := tr.Update("Raider 319", "FA-18C_hornet", ship, Sample{At: t0.Add(time.Duration(i) * 200 * time.Millisecond), Lat: lat, Lon: lon, AltM: alt}); c != "" {
			calls = append(calls, c)
		}
		if len(tr.InGroove()) > 0 {
			inGroove = true
		}
	}
	return calls, inGroove
}

func TestCaseIInitialIsNotAGroove(t *testing.T) {
	for _, c := range []int{0, 1, 2} {
		if calls, in := flyInitial(t, c); in || len(calls) > 0 {
			t.Errorf("case %d: in groove %v, calls %v", c, in, calls)
		}
	}
}

func TestCaseIIIStraightInStillTracked(t *testing.T) {
	if _, in := flyInitial(t, 3); !in {
		t.Error("case III straight-in was not tracked")
	}
}

func TestDownwindOpensTheGroove(t *testing.T) {
	tr := NewTracker(NimitzParams())
	casePattern(tr, "Raider 319", 1.2, 475)
	if !tr.downwindSinceInitial("Raider 319") {
		t.Error("after break and abeam the groove should be open")
	}
}

// A Case II jet that never saw the ship flies straight in like Case III.
func TestCaseIIStraightInIsTracked(t *testing.T) {
	tr := NewTracker(NimitzParams())
	tr.Case = func() int { return 2 }
	tr.StraightIn = func(cs string) bool { return cs == "Raider 319" }
	if got := tr.caseFor("Raider 319"); got != 3 {
		t.Errorf("converted jet case %d, want 3", got)
	}
	if got := tr.caseFor("Raider 302"); got != 2 {
		t.Errorf("other jet case %d, want 2", got)
	}
}

func histJet(tr *Tracker, cs string, legs ...[3]float64) {
	// each leg: trackRel, aft (nm), seconds
	t0 := time.Date(2026, 12, 5, 19, 0, 0, 0, time.UTC)
	if tr.hist == nil {
		tr.hist = make(map[string][]patSample)
	}
	at := t0
	for _, l := range legs {
		for i := 0; i < int(l[2]); i++ {
			tr.hist[cs] = append(tr.hist[cs], patSample{at: at, aft: l[1] * mPerNm, trackRel: l[0]})
			at = at.Add(time.Second)
		}
	}
}

// Initial, break, downwind, then a wide 180 rolling out 2 nm astern (Raider 035,
// Foothold 2026-12-05 19:10): the roll-out looks like an initial, but he has
// flown the pattern, so the groove is open.
func TestWideRollOutKeepsTheGrooveOpen(t *testing.T) {
	tr := NewTracker(NimitzParams())
	histJet(tr, "Raider 035", [3]float64{0, 3, 30}, [3]float64{180, 0, 60}, [3]float64{0, 2, 20})
	if !tr.downwindSinceInitial("Raider 035") {
		t.Error("a wide roll-out after a downwind closed the groove")
	}
}

// A downwind first, then a long run up the wake, is still not a pass.
func TestDownwindThenLongInitialStillBlocks(t *testing.T) {
	tr := NewTracker(NimitzParams())
	histJet(tr, "Raider 319", [3]float64{180, 0, 60}, [3]float64{0, 3, 60})
	if tr.downwindSinceInitial("Raider 319") {
		t.Error("an initial after the downwind should still block")
	}
}
