package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/paulmach/orb"
)

// fakePicture is a Tacview picture with one jet in it.
type fakePicture struct {
	pos      orb.Point
	hdgTrue  float64
	have     bool
	released bool
	ground   []tacviewGround
	impacts  []tacviewImpact
}

func (f *fakePicture) Contact(string) (orb.Point, float64, bool) { return f.pos, f.hdgTrue, f.have }
func (f *fakePicture) WeaponReleasedNear(orb.Point, float64, time.Time) bool {
	return f.released
}
func (f *fakePicture) GroundObjects() []tacviewGround { return f.ground }
func (f *fakePicture) Impacts(since time.Time) []tacviewImpact {
	var out []tacviewImpact
	for _, i := range f.impacts {
		if !i.At.Before(since) {
			out = append(out, i)
		}
	}
	return out
}

// place puts the jet nm miles from ref on magnetic bearing brgMag (from ref),
// heading hdgMag, using target 1's variation. The position is true (lat/lon), so target 1's grid
// convergence is added; the heading is Tacview's, already off map-grid north.
func (f *fakePicture) place(ref orb.Point, brgMag, nm, hdgMag float64) {
	const mv = 7.21
	b := (brgMag + mv + caucasusTaskingTargets[0].Conv) * math.Pi / 180
	lat := ref[1] + nm*math.Cos(b)/60
	lon := ref[0] + nm*math.Sin(b)/(60*math.Cos(ref[1]*math.Pi/180))
	f.pos, f.hdgTrue, f.have = orb.Point{lon, lat}, math.Mod(hdgMag+mv, 360), true
}

const hitman = "Hitman one one"

func newJTACBoard(t *testing.T) (*taskingBoard, *time.Time) {
	t.Helper()
	b, clock := newTestTaskingBoard(caucasusTaskingTargets) // always target 1, Falcon
	b.jtacs = []*jtacNet{{Spoken: hitman, FreqMHz: 61.0}}
	return b, clock
}

// With a JTAC, Command names no target: it hands the flight to Hitman, who
// draws one at check-in. Coming back to Command for more gets a new target.
func TestJTACCommandHandsOff(t *testing.T) {
	b, _ := newJTACBoard(t)
	pic := &fakePicture{}
	want := "Raider 11, Command, contact Hitman one one on six one point zero zero zero for tasking."
	if got := b.Response("Command, Raider 11, request tasking", "Raider 11", "Command"); got != want {
		t.Errorf("request = %q, want %q", got, want)
	}
	if got := b.Response("Command, Raider 11, copy", "Raider 11", "Command"); got != "Raider 11, Command, switch Hitman one one, good hunting." {
		t.Errorf("Command readback = %q", got)
	}
	if got := b.Response("Command, Raider 11, copy", "Raider 11", "Command"); got != "" {
		t.Errorf("second copy = %q, want silence", got)
	}
	if got := b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic); !strings.Contains(got, "target 1, Valley Road Bridge") {
		t.Fatalf("first check-in = %q", got)
	}
	// Re-checking in mid-run repeats the same card.
	if got := b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic); !strings.Contains(got, "target 1,") {
		t.Errorf("repeat check-in = %q, want the same target", got)
	}
	b.Response("Command, Raider 11, request tasking", "Raider 11", "Command")
	if got := b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic); !strings.Contains(got, "target 2, Artillery Park") {
		t.Errorf("check-in after a new Command request = %q, want the next target", got)
	}
}

// Asking Hitman directly for more after a run also draws a new target.
func TestJTACRequestTaskingAfterRun(t *testing.T) {
	b, _ := newJTACBoard(t)
	pic := &fakePicture{}
	b.JTACResponse("Hitman, Raider 11, checking in", "Raider 11", hitman, pic)
	b.JTACResponse("Hitman, Raider 11, in from the south", "Raider 11", hitman, pic)
	b.JTACResponse("Hitman, Raider 11, off", "Raider 11", hitman, pic)
	if got := b.JTACResponse("Hitman, Raider 11, request tasking", "Raider 11", hitman, pic); !strings.Contains(got, "target 2,") {
		t.Errorf("request after run = %q, want target 2", got)
	}
}

// The whole run with a picture: check-in, readback, IP inbound at the IP,
// in call inside the window, cleared hot, off.
func TestJTACFullRun(t *testing.T) {
	b, _ := newJTACBoard(t)
	tgt := caucasusTaskingTargets[0]
	pic := &fakePicture{}
	b.Response("Command, Raider 11, request tasking", "Raider 11", "Command")

	pic.place(tgt.IPPos, 0, 1, 90) // at Falcon
	got := b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic)
	if want := "Raider 11, Hitman one one, target 1, Valley Road Bridge. line 1, IP Falcon. line 2, heading three-four-three. line 3, distance eight point seven miles. Read back."; got != want {
		t.Errorf("check-in = %q, want %q", got, want)
	}

	// Our own brief heard back must not pass as the readback.
	if got := b.JTACResponse("Raider 11, Hitman 1-1, target 1, Valley Road Bridge. line 1, IP Falcon. line 2, heading three-four-three.", "Raider 11", hitman, pic); got != "" {
		t.Errorf("echoed brief = %q, want no reply", got)
	}

	// Chatter gets nothing.
	if got := b.JTACResponse("Hitman, Raider 11, stand by", "Raider 11", hitman, pic); got != "" {
		t.Errorf("chatter = %q, want no reply", got)
	}

	// Block 1 is not checked (only line 6 is): any readback is correct, lines 4-6 follow.
	got = b.JTACResponse("Hitman, Raider 11, IP Falcon, heading 359, distance 8.7", "Raider 11", hitman, pic)
	if !strings.Contains(got, "readback correct. line 4, elevation two six one five feet MSL. line 5, target, Road bridge") || !strings.HasSuffix(got, "Read back.") {
		t.Errorf("block 2 = %q", got)
	}
	// The pilot can ask for it again, or for one line.
	if got := b.JTACResponse("Hitman, Raider 11, say again", "Raider 11", hitman, pic); !strings.Contains(got, "line 4, elevation") {
		t.Errorf("say again = %q", got)
	}
	if got := b.JTACResponse("Hitman, Raider 11, say again line 6", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, line 6, location Golf Juliet, three one niner one six, six four five seven four." {
		t.Errorf("say again line 6 = %q", got)
	}
	// Block 2: only the location is checked. A wrong one gets line 6 again;
	// elevation and target are never checked.
	got = b.JTACResponse("Hitman, Raider 11, elevation 9999, location Golf Juliet 31916 12345", "Raider 11", hitman, pic)
	if !strings.HasPrefix(got, "Raider 11, Hitman one one, negative, readback incorrect. line 6, location Golf Juliet") {
		t.Errorf("wrong location = %q", got)
	}
	got = b.JTACResponse("Hitman, Raider 11, location Golf Juliet 31916 64574", "Raider 11", hitman, pic)
	if !strings.Contains(got, "readback correct. line 7") {
		t.Errorf("block 2 readback = %q", got)
	}
	if !strings.Contains(got, "line 7, no mark") && !strings.Contains(got, "line 7, mark") || !strings.Contains(got, "line 9, egress, back to Falcon, angels 15.") {
		t.Errorf("block 3 = %q", got)
	}
	if got := b.JTACResponse("Hitman, Raider 11, copy", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, confirmed. Report IP inbound." {
		t.Errorf("confirmed = %q", got)
	}

	pic.place(tgt.IPPos, 0, 1, 343)
	if got := b.JTACResponse("Hitman, Raider 11, IP inbound", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, continue." {
		t.Errorf("IP inbound = %q", got)
	}

	// 5 nm short of the target on the run-in (target bears 329 = jet is on 149 from it).
	pic.place(tgt.TgtPos, 163, 5, 343)
	if got := b.JTACResponse("Hitman, Raider 11, in from the southeast", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, cleared hot." {
		t.Errorf("in call = %q", got)
	}

	// The release call (operator 2026-10-15).
	if got := b.JTACResponse("Hitman 1-1, Raider 11, pickle times 4 on target", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, copy pickle, will report BDA." {
		t.Errorf("pickle = %q", got)
	}
	if got := b.JTACResponse("Hitman 1-1, Raider 11, rifle", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, copy rifle, will report BDA." {
		t.Errorf("rifle = %q", got)
	}

	pic.place(tgt.TgtPos, 163, 1, 200)
	if got := b.JTACResponse("Hitman, Raider 11, off", "Raider 11", hitman, pic); !strings.Contains(got, "copy off. Egress back to Falcon, angels 15.") {
		t.Errorf("off = %q", got)
	}
	// 2026-10-15: our "copy off" heard back was answered every ~16 s. A second
	// "off" in the same pass gets nothing.
	if got := b.JTACResponse("Raider 11, Hitman 11, copy off. Egress back to Falcon, angels 15. Report IP inbound for re-attack.", "Raider 11", hitman, pic); got != "" {
		t.Errorf("second off in the pass = %q, want no reply", got)
	}
}

// A release call after a 9-line is the attack even before IP inbound or after
// an abort (loosened 2026-11-11: "negative, not cleared" left the pilot with
// no BDA). With no 9-line passed it is still refused.
func TestJTACPickleNotClearedAnswered(t *testing.T) {
	b, _ := newJTACBoard(t)
	pic := &fakePicture{}
	b.Response("Command, Raider 11, request tasking", "Raider 11", "Command")
	b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic)
	if got := b.JTACResponse("Hitman 1-1, Raider 11, pickle", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, copy pickle, will report BDA." {
		t.Errorf("pickle after the 9-line = %q", got)
	}
}

// Raider 302's 2026-10-15 16:08-16:13 pass, no picture: IP inbound, then
// "pickle" with no in call, then "request BDA".
func TestJTACPickleOffIPInboundIsTheAttack(t *testing.T) {
	b, clock := newJTACBoard(t)
	tgt := caucasusTaskingTargets[0]
	pic := &fakePicture{}
	b.Response("Command, Raider 11, request tasking", "Raider 11", "Command")
	b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic)
	b.JTACResponse("Hitman, Raider 11, IP inbound", "Raider 11", hitman, pic)
	if got := b.JTACResponse("Hitman 1-1, Raider 3-0-2, pickle times one", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, copy pickle, will report BDA." {
		t.Errorf("pickle off IP inbound = %q", got)
	}
	*clock = clock.Add(30 * time.Second)
	pic.impacts = []tacviewImpact{{Pos: tgt.TgtPos, At: *clock}}
	if got := b.JTACResponse("Hitman 1-1, Raider 11, request BDA", "Raider 11", hitman, pic); strings.Contains(got, "no attack yet") || !strings.Contains(got, "BDA.") {
		t.Errorf("BDA after the release = %q", got)
	}
}

// Released with no clearance at all (after an abort): "request BDA" still
// counts the impacts since the brief.
func TestJTACBDAWithoutClearedHot(t *testing.T) {
	b, clock := newJTACBoard(t)
	tgt := caucasusTaskingTargets[0]
	pic := &fakePicture{}
	b.Response("Command, Raider 11, request tasking", "Raider 11", "Command")
	b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic)
	if got := b.JTACResponse("Hitman 1-1, Raider 11, request BDA", "Raider 11", hitman, pic); !strings.Contains(got, "no attack yet") {
		t.Errorf("BDA with nothing dropped = %q", got)
	}
	*clock = clock.Add(time.Minute)
	pic.impacts = []tacviewImpact{{Pos: tgt.TgtPos, At: *clock}}
	if got := b.JTACResponse("Hitman 1-1, Raider 11, request BDA", "Raider 11", hitman, pic); strings.Contains(got, "no attack yet") {
		t.Errorf("BDA after an uncleared release = %q", got)
	}
}

// A bare "inbound" after IP inbound, near the target, is the in call
// (2026-10-15 16:10:31 / 16:11:38). A repeated "IP inbound" stays IP inbound.
func TestJTACSecondInboundIsTheInCall(t *testing.T) {
	b, _ := newJTACBoard(t)
	tgt := caucasusTaskingTargets[0]
	pic := &fakePicture{}
	b.Response("Command, Raider 11, request tasking", "Raider 11", "Command")
	pic.place(tgt.IPPos, 0, 1, 343)
	b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic)
	if got := b.JTACResponse("Hitman, Raider 11, IP inbound", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, continue." {
		t.Fatalf("IP inbound = %q", got)
	}
	if got := b.JTACResponse("Hitman, Raider 11, IP inbound", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, continue." {
		t.Errorf("repeated IP inbound = %q, want continue", got)
	}
	pic.place(tgt.TgtPos, 163, 5, 343) // on the run-in, 5 nm out
	if got := b.JTACResponse("Hitman 1-1, Raider 11, inbound", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, cleared hot." {
		t.Errorf("second inbound = %q, want cleared hot", got)
	}
}

// IP inbound accepted off the run-in line gets the run-in heading (Granite's
// 169 with the jet on 109, 2026-10-15 16:10-16:12).
func TestJTACIPInboundOffAxisGetsRunIn(t *testing.T) {
	b, _ := newJTACBoard(t)
	tgt := caucasusTaskingTargets[0] // Falcon, run-in 343, window 323-003
	pic := &fakePicture{}
	b.Response("Command, Raider 11, request tasking", "Raider 11", "Command")
	pic.place(tgt.IPPos, 0, 1, 343)
	b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic)
	pic.place(tgt.TgtPos, 240, 8, 60) // west of the target: it bears ~060
	if got := b.JTACResponse("Hitman, Raider 11, IP inbound", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, continue. Run in heading three-four-three from Falcon." {
		t.Errorf("off-axis IP inbound = %q", got)
	}
}

// An in call outside the final attack heading is waved off.
func TestJTACInOutsideWindowAborts(t *testing.T) {
	b, _ := newJTACBoard(t)
	tgt := caucasusTaskingTargets[0]
	pic := &fakePicture{}
	b.JTACResponse("Hitman, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic)

	pic.place(tgt.TgtPos, 90, 5, 270) // coming in from the east, heading 270: window is 329-009
	got := b.JTACResponse("Hitman, Raider 11, in from the east", "Raider 11", hitman, pic)
	if !strings.Contains(got, "abort, abort, abort. Outside final attack heading") {
		t.Errorf("in call outside window = %q, want abort", got)
	}
	// After the wave-off the flight goes round again from the IP.
	pic.place(tgt.TgtPos, 163, 5, 355)
	if got := b.JTACResponse("Hitman, Raider 11, in from the southeast", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, cleared hot." {
		t.Errorf("re-attack in call = %q", got)
	}
}

// IP inbound away from the IP is refused with where the IP is.
func TestJTACInboundNotAtIP(t *testing.T) {
	b, _ := newJTACBoard(t)
	tgt := caucasusTaskingTargets[0]
	pic := &fakePicture{}
	b.JTACResponse("Hitman, Raider 11, checking in", "Raider 11", hitman, pic)
	pic.place(tgt.IPPos, 270, 20, 90) // 20 nm west of Falcon
	got := b.JTACResponse("Hitman, Raider 11, IP inbound", "Raider 11", hitman, pic)
	if !strings.Contains(got, "negative, you are not at Falcon. Falcon bears zero-eight-niner for 20.") {
		t.Errorf("IP inbound far from IP = %q", got)
	}
}

// Check-in far from the IP gets the 9-line plus where the IP is.
func TestJTACCheckInGivesIPBearing(t *testing.T) {
	b, _ := newJTACBoard(t)
	pic := &fakePicture{}
	pic.place(caucasusTaskingTargets[0].IPPos, 180, 30, 0) // 30 nm south of Falcon
	got := b.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic)
	if !strings.Contains(got, "Falcon bears zero-zero-zero for 30.") {
		t.Errorf("check-in far out = %q", got)
	}
}

// No Tacview picture: the exchange still runs and clears hot.
func TestJTACNoPictureClearsHot(t *testing.T) {
	b, _ := newJTACBoard(t)
	pic := &fakePicture{}
	b.JTACResponse("Hitman, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic)
	if got := b.JTACResponse("Hitman, Raider 11, IP inbound", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, continue." {
		t.Errorf("IP inbound = %q", got)
	}
	if got := b.JTACResponse("Hitman, Raider 11, in from the south", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, cleared hot." {
		t.Errorf("in call = %q", got)
	}
}

// An in call before any 9-line is not cleared.
func TestJTACInWithoutCheckIn(t *testing.T) {
	b, _ := newJTACBoard(t)
	got := b.JTACResponse("Hitman, Raider 11, in from the south", "Raider 11", hitman, &fakePicture{})
	if !strings.Contains(got, "no 9-line passed") {
		t.Errorf("in without check-in = %q", got)
	}
}

func clearedFlight(t *testing.T) (*taskingBoard, *fakePicture) {
	t.Helper()
	b, _ := newJTACBoard(t)
	tgt := caucasusTaskingTargets[0]
	pic := &fakePicture{}
	b.JTACResponse("Hitman, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic)
	pic.place(tgt.TgtPos, 163, 6, 343)
	if got := b.JTACResponse("Hitman, Raider 11, in from the southeast", "Raider 11", hitman, pic); !strings.Contains(got, "cleared hot") {
		t.Fatalf("setup in call = %q", got)
	}
	return b, pic
}

// After cleared hot, a run that swings outside the window while still
// pointed at the target is aborted, but only after jtacWatchSamples samples, inside jtacWatchHdgNm.
func TestJTACWatchAbortsOffAxisRun(t *testing.T) {
	b, pic := clearedFlight(t)
	tgt := caucasusTaskingTargets[0]
	// 5 nm east of the target, nose on it: heading 270, outside 303-343 + 10.
	pic.place(tgt.TgtPos, 90, 5, 270)
	for i := 0; i < jtacWatchSamples-1; i++ {
		if out := b.jtacWatch(hitman, pic); len(out) != 0 {
			t.Fatalf("sample %d aborted already: %v", i+1, out)
		}
	}
	out := b.jtacWatch(hitman, pic)
	if len(out) != 1 || !strings.HasPrefix(out[0], "Raider 11, Hitman one one, abort, abort, abort.") {
		t.Fatalf("second sample = %v, want one abort", out)
	}
	if out := b.jtacWatch(hitman, pic); len(out) != 0 {
		t.Errorf("abort repeated: %v", out)
	}
}

// Pulling off (target well off the nose) and a seen release are not aborts.
func TestJTACWatchIgnoresPullOffAndRelease(t *testing.T) {
	b, pic := clearedFlight(t)
	tgt := caucasusTaskingTargets[0]
	pic.place(tgt.TgtPos, 163, 4, 60) // turning away hard
	for i := 0; i < 3; i++ {
		if out := b.jtacWatch(hitman, pic); len(out) != 0 {
			t.Fatalf("pull-off aborted: %v", out)
		}
	}

	b, pic = clearedFlight(t)
	pic.released = true
	pic.place(tgt.TgtPos, 90, 5, 270)
	for i := 0; i < 3; i++ {
		if out := b.jtacWatch(hitman, pic); len(out) != 0 {
			t.Fatalf("aborted after release: %v", out)
		}
	}
}

func TestJTACCallsign(t *testing.T) {
	for in, want := range map[string]string{
		"Hitman 1-1, Raider 11, checking in":     "Raider 11",
		"Hitman 1-1 Raider 11 in from the north": "Raider 11",
		"Hitman, Raider 11, IP inbound":          "Raider 11",
		"Hitman one one, Venom 21 off":           "Venom 21",
		"Hitman 1-1, Raider 11 in":               "Raider 11",
		"Hitman 1-1 Raider 11 abort abort abort": "Raider 11",
		// DCS3 2026-10-17.
		"Hitman 1-1 and Raider 3-0-3, checking in.": "Raider 303",
		"Hitman 1-1, ready with 303, IP inbound.":   "Raider 303",
		"Hey man 1-1, Raider 303, IP inbound.":      "Raider 303",
		"Hitman 3-306, IP inbound for Falcon.":      "",
	} {
		if got := jtacCallsign(in); got != want {
			t.Errorf("jtacCallsign(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInWindow(t *testing.T) {
	cases := []struct {
		hdg, lo, hi, slack float64
		want               bool
	}{
		{329, 309, 349, 0, true}, {300, 309, 349, 0, false}, {300, 309, 349, 10, true},
		{5, 350, 30, 0, true}, {340, 350, 30, 0, false}, {345, 350, 30, 10, true},
	}
	for _, c := range cases {
		if got := inWindow(c.hdg, c.lo, c.hi, c.slack); got != c.want {
			t.Errorf("inWindow(%v, %v-%v, ±%v) = %v", c.hdg, c.lo, c.hi, c.slack, got)
		}
	}
}

// The tracker keeps heading and notes weapon releases.
func TestMiniTacviewHeadingAndWeapons(t *testing.T) {
	store := newTacviewPositions()
	p := newMiniTacviewParser(store)
	p.handleLine("0,ReferenceLongitude=41,ReferenceLatitude=42")
	p.handleLine("a1,T=0.9|0.4|5000|0|0|336|1|2|335.5,Type=Air+FixedWing,Pilot=Raider 11,Name=FA-18C_hornet,Coalition=Enemies")
	info := store.Info("Raider 11")
	if !info.HasHeading || info.HeadingDeg != 335.5 {
		t.Errorf("heading = %v %v, want 335.5", info.HeadingDeg, info.HasHeading)
	}
	pos, _ := store.Get("Raider 11")
	p.handleLine("b2,T=0.9|0.4|4900|0|0|336,Type=Weapon+Bomb,Name=GBU-31")
	if _, ok := store.Get("GBU-31"); ok {
		t.Error("a bomb was stored as a contact")
	}
	if !store.WeaponReleasedNear(pos, 1.5, time.Now().Add(-time.Minute)) {
		t.Error("release not seen")
	}
}

func TestSRSModulation(t *testing.T) {
	for f, want := range map[float64]string{61.0: "FM", 60.0: "FM", 30.0: "FM", 128.6: "AM", 282.0: "AM", 306.2: "AM"} {
		if got := srsModulationName(f); got != want {
			t.Errorf("srsModulationName(%v) = %s, want %s", f, got, want)
		}
	}
}

// ── BDA ──────────────────────────────────────────────────────────────────────

// offset moves p n metres north and e metres east.
func offset(p orb.Point, n, e float64) orb.Point {
	return orb.Point{p[0] + e/(111320*math.Cos(p[1]*math.Pi/180)), p[1] + n/111320}
}

// groundAt puts every placed object of a target in the picture, alive, a few
// metres off where the builder put it.
func groundAt(num int) []tacviewGround {
	var g []tacviewGround
	for i, o := range caucasusBDA[num].Objects {
		g = append(g, tacviewGround{ID: fmt.Sprint(100 + i), Pos: offset(o.Pos, 4, -3), Alive: true})
	}
	return g
}

// A clean pass on the fuel depot: Hitman waits for the bombs to settle, then
// gives impacts and the kill count, priority objects first, once.
func TestJTACBDAAfterPass(t *testing.T) {
	b, clock := newJTACBoard(t)
	b.intn = func(n int) int { return 3 } // fourth free target = 4, Fuel Depot
	tgt := caucasusTaskingTargets[3]
	pic := &fakePicture{}
	b.JTACResponse("Hitman, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic) // no picture: cleared hot unchecked
	if got := b.JTACResponse("Hitman, Raider 11, in from the east", "Raider 11", hitman, pic); !strings.Contains(got, "cleared hot") {
		t.Fatalf("in call = %q", got)
	}
	pic.ground = groundAt(4)
	pic.ground[0].Alive, pic.ground[1].Alive, pic.ground[8].Alive = false, false, false // two large tanks, a fuel truck
	*clock = clock.Add(20 * time.Second)
	pic.impacts = []tacviewImpact{
		{Pos: offset(tgt.TgtPos, 30, 0), At: *clock, Shooter: "Raider 11"},
		{Pos: offset(tgt.TgtPos, 0, 200), At: *clock, Shooter: "Raider 11"},
		{Pos: offset(tgt.TgtPos, 0, 0), At: *clock, Shooter: "Venom 21"}, // someone else's
	}
	if out := b.jtacWatch(hitman, pic); len(out) != 0 {
		t.Fatalf("BDA before the bombs settled: %v", out)
	}
	*clock = clock.Add(bdaSettle)
	out := b.jtacWatch(hitman, pic)
	// intn 3 picks wording 3 mod n: "Partial effects.", "Cleared to re-attack".
	want := "Raider 11, Hitman one one, BDA. 2 impacts, closest 30 metres north of the aim point. Partial effects. Large tanks, 2 of 4 destroyed. 3 of 14 on target destroyed. Cleared to re-attack, report IP inbound from Indigo."
	if len(out) != 1 || out[0] != want {
		t.Fatalf("BDA = %v\nwant %q", out, want)
	}
	if out := b.jtacWatch(hitman, pic); len(out) != 0 {
		t.Errorf("BDA repeated: %v", out)
	}
	// Asked for again, it is given again.
	if got := b.JTACResponse("Hitman, Raider 11, request BDA", "Raider 11", hitman, pic); got != want {
		t.Errorf("request BDA = %q", got)
	}
}

func TestBDAText(t *testing.T) {
	t1, t2, t4 := caucasusTaskingTargets[0], caucasusTaskingTargets[2], caucasusTaskingTargets[4] // bridge, rail bridge + no-strike, command post
	now := time.Now()
	hit := func(p orb.Point) []tacviewImpact { return []tacviewImpact{{Pos: p, At: now}} }
	first := func(int) int { return 0 }
	bda := func(cs string, tt taskingTarget, g []tacviewGround, imps []tacviewImpact) (string, bdaOutcome) {
		return bdaFor(cs, hitman, tt, g, imps, first)
	}

	// Bridge: no damage picture, the checkpoint is counted - partial effects.
	g := groundAt(1)
	g[0].Alive = false
	got, out := bda("Raider 11", t1, g, hit(t1.TgtPos))
	if want := "Raider 11, Hitman one one, BDA. Impact on the aim point. Partial effects. Unable to assess the bridge. Checkpoint, 1 of 4 destroyed. Re-attack approved, report IP inbound from Falcon."; got != want || out != bdaPartial {
		t.Errorf("Valley Road Bridge = %q (%d)", got, out)
	}
	// Kuban Rail Bridge: nothing to assess, so the pilot is asked; an impact
	// on the road bridge is called out.
	got, out = bda("Raider 11", t2, nil, hit(kubanRoadBridge))
	if !strings.Contains(got, "Impact on the no-strike road bridge, check your aim point.") ||
		!strings.HasSuffix(got, "Unable to assess, smoke and dust over the target. Say your observed effects.") || out != bdaUnable {
		t.Errorf("Kuban Rail Bridge = %q (%d)", got, out)
	}
	// Command post with nothing in the picture: impacts, then ask the pilot.
	got, out = bda("Raider 11", t4, nil, hit(offset(t4.TgtPos, -150, 0)))
	if want := "Raider 11, Hitman one one, BDA. Impact 150 metres south of the aim point. Unable to assess, smoke and dust over the target. Say your observed effects."; got != want || out != bdaUnable {
		t.Errorf("no picture = %q (%d)", got, out)
	}
	// Seen and nothing destroyed: no effects, and a correction from the
	// closest miss (150 m south -> correct north 150).
	got, out = bda("Raider 11", t4, groundAt(5), hit(offset(t4.TgtPos, -150, 0)))
	if want := "Raider 11, Hitman one one, BDA. Impact 150 metres south of the aim point. No effects observed. Re-attack, correct north 150. Report IP inbound from Javelin."; got != want || out != bdaNoEffect {
		t.Errorf("miss = %q (%d)", got, out)
	}
	// On the aim point and still nothing: re-attack, no correction.
	if got, _ := bda("Raider 11", t4, groundAt(5), hit(t4.TgtPos)); !strings.HasSuffix(got, "No effects observed. Re-attack approved, report IP inbound from Javelin.") {
		t.Errorf("no effects on the aim point = %q", got)
	}
	// Single primary object, then everything down.
	g = groundAt(5)
	g[0].Alive = false
	if got := bdaKillText(caucasusBDA[5], g); got != "Command building destroyed. 1 of 14 on target destroyed." {
		t.Errorf("command building = %q", got)
	}
	// The priority object down is good effects, mission successful.
	got, out = bda("Raider 11", t4, g, hit(t4.TgtPos))
	if want := "Raider 11, Hitman one one, BDA. Impact on the aim point. Good effects on target. Command building destroyed. 1 of 14 on target destroyed. Mission successful. Thanks for the help. Egress angels 13, report ready for further tasking."; got != want || out != bdaGood {
		t.Errorf("priority down = %q (%d)", got, out)
	}
	for i := range g {
		g[i].Alive = false
	}
	if got := bdaKillText(caucasusBDA[5], g); got != bdaDestroyed {
		t.Errorf("all down = %q", got)
	}
	// Operator 2026-10-15: "target destroyed Raider XX thanks for the help".
	got, _ = bda("Raider 302", t4, g, hit(t4.TgtPos))
	if want := "Raider 302, Hitman one one, BDA. Impact on the aim point. Good effects on target. Target destroyed, Raider 302. Thanks for the help. Egress angels 13, report ready for further tasking."; got != want {
		t.Errorf("all down BDA = %q", got)
	}
	// The other wordings come round too.
	last := func(n int) int { return n - 1 }
	got, _ = bdaFor("Raider 302", hitman, t4, g, hit(t4.TgtPos), last)
	if !strings.Contains(got, " Shack. ") || !strings.Contains(got, " Good work. ") {
		t.Errorf("last wordings = %q", got)
	}
}

// Hitman could not assess, so he asks; the pilot's own effects close it.
func TestBDAPilotEffects(t *testing.T) {
	b, clock := newJTACBoard(t)
	b.intn = func(int) int { return 2 } // third free target = 3, Kuban Rail Bridge
	pic := &fakePicture{}
	b.JTACResponse("Hitman, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic)
	b.JTACResponse("Hitman, Raider 11, in from the east", "Raider 11", hitman, pic)
	tgt := caucasusTaskingTargets[2]
	*clock = clock.Add(20 * time.Second)
	pic.impacts = []tacviewImpact{{Pos: tgt.TgtPos, At: *clock, Shooter: "Raider 11"}}
	*clock = clock.Add(bdaSettle)
	if out := b.jtacWatch(hitman, pic); len(out) != 1 || !strings.Contains(out[0], "Pass your effects.") {
		t.Fatalf("BDA = %v", out)
	}
	if got := b.JTACResponse("Hitman 1-1, Raider 11, bridge dropped", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, copy, good hits. Good work. Report ready for further tasking." {
		t.Errorf("good effects = %q", got)
	}
	// Answered once only.
	if got := b.JTACResponse("Hitman 1-1, Raider 11, bridge dropped", "Raider 11", hitman, pic); strings.Contains(got, "copy, good") {
		t.Errorf("second report = %q", got)
	}
	// Asked again, a miss gets a re-attack.
	b.JTACResponse("Hitman 1-1, Raider 11, request BDA", "Raider 11", hitman, pic)
	if got := b.JTACResponse("Hitman 1-1, Raider 11, no effects, missed long", "Raider 11", hitman, pic); got != "Raider 11, Hitman one one, copy, no effects. Re-attack approved, report IP inbound from Hammer." {
		t.Errorf("no effects = %q", got)
	}
	// "Ready for further tasking" is a new tasking.
	if !isTaskingRequest("hitman 1-1, raider 11, ready for further tasking") {
		t.Error("ready for further tasking is not a tasking request")
	}
}

func TestPilotEffects(t *testing.T) {
	for in, want := range map[string]int{
		"hitman, raider 11, bridge down":        1,
		"raider 11, good effects":               1,
		"raider 11, shack":                      1,
		"raider 11, no effect":                  -1,
		"raider 11, missed":                     -1,
		"hitman 1-1, raider 11, ip inbound":     0,
		"hitman 1-1, raider 11, off, egressing": 0,
	} {
		if got := pilotEffects(in); got != want {
			t.Errorf("pilotEffects(%q) = %d, want %d", in, got, want)
		}
	}
}

// Every way a kill can show up in the stream is taken, and a new mission
// clears the picture.
func TestMiniTacviewGroundKillsAndImpacts(t *testing.T) {
	store := newTacviewPositions()
	p := newMiniTacviewParser(store)
	p.handleLine("0,ReferenceTime=2026-10-14T10:00:00Z")
	p.handleLine("0,ReferenceLongitude=41,ReferenceLatitude=42")
	p.handleLine("a1,T=0.80|0.36|3000|0|0|300|1|2|300,Type=Air+FixedWing,Pilot=Raider 11,Name=FA-18C_hornet")
	p.handleLine("g1,T=0.806|0.365|10,Type=Ground+Static+Building,Name=Tank")
	p.handleLine("g2,T=0.807|0.365|10,Type=Ground+Static+Building,Name=Tank")
	p.handleLine("g3,T=0.808|0.365|10,Type=Ground+Heavy+Armor+Vehicle,Name=ATZ-10")
	p.handleLine("g4,T=0.809|0.365|10,Type=Ground+Static+Building,Name=Tank")
	if n := len(store.GroundObjects()); n != 4 {
		t.Fatalf("ground objects = %d, want 4", n)
	}
	p.handleLine("-g1")                   // removed
	p.handleLine("0,Event=Destroyed|g2|") // event
	p.handleLine("g3,Name=ATZ-10 wreck")  // turned into a wreck (no position change)
	p.handleLine("g3,T=0.808|0.365|10")
	alive := map[string]bool{}
	for _, g := range store.GroundObjects() {
		alive[g.ID] = g.Alive
	}
	if alive["g1"] || alive["g2"] || alive["g3"] || !alive["g4"] {
		t.Errorf("alive = %v, want only g4", alive)
	}
	// A bomb with a Parent, and one without (named by proximity).
	p.handleLine("w1,T=0.80|0.36|2900,Type=Weapon+Bomb,Name=GBU-31,Parent=a1")
	p.handleLine("w1,T=0.806|0.365|20")
	p.handleLine("-w1")
	p.handleLine("w2,T=0.801|0.361|2900,Type=Weapon+Bomb,Name=Mk-84")
	p.handleLine("w2,T=0.807|0.364|15")
	p.handleLine("0,Event=Destroyed|w2|")
	p.handleLine("-w2") // second report of the same end: ignored
	imps := store.Impacts(time.Time{})
	if len(imps) != 2 || imps[0].Shooter != "Raider 11" || imps[1].Shooter != "Raider 11" {
		t.Fatalf("impacts = %+v", imps)
	}
	if d := metresBetween(imps[0].Pos, orb.Point{41.806, 42.365}); d > 1 {
		t.Errorf("impact %f m from its last position", d)
	}
	// Same mission resent (reconnect): kills stay. New mission: cleared.
	p.handleLine("0,ReferenceTime=2026-10-14T10:00:00Z")
	if len(store.Impacts(time.Time{})) != 2 {
		t.Error("reconnect cleared the impacts")
	}
	p.handleLine("0,ReferenceTime=2026-10-14T12:00:00Z")
	if len(store.GroundObjects()) != 0 || len(store.Impacts(time.Time{})) != 0 {
		t.Error("new mission kept the old picture")
	}
}

// Two JTACs, one sector each (operator 2026-10-16: Hitman 2-1 on 62.000).
func newTwoJTACBoard(t *testing.T) (cmd, kuban, cherkessk *taskingBoard) {
	t.Helper()
	cmd, clock := newTestTaskingBoard(caucasusTaskingTargets)
	kuban, _ = newTestTaskingBoard(sectorTargets(caucasusTaskingTargets, "Kuban Valley"))
	cherkessk, _ = newTestTaskingBoard(sectorTargets(caucasusTaskingTargets, "Cherkessk"))
	kuban.now = func() time.Time { return *clock }
	cherkessk.now = kuban.now
	cmd.jtacs = []*jtacNet{
		{Spoken: hitman, FreqMHz: 61.0, board: kuban},
		{Spoken: "Hitman two one", FreqMHz: 62.0, board: cherkessk},
	}
	return cmd, kuban, cherkessk
}

func TestSectorTargets(t *testing.T) {
	if got := len(sectorTargets(caucasusTaskingTargets, "Kuban Valley")); got != 3 {
		t.Errorf("Kuban Valley targets = %d, want 3", got)
	}
	ch := sectorTargets(caucasusTaskingTargets, "cherkessk")
	if len(ch) != 2 || ch[0].Number != 4 || ch[1].Number != 5 {
		t.Errorf("Cherkessk targets = %+v, want 4 and 5", ch)
	}
}

// Each JTAC only ever briefs its own sector, and Command names the JTAC it
// picked in both the handoff and the "switch" readback.
func TestTwoJTACsSplitBySector(t *testing.T) {
	cmd, kuban, cherkessk := newTwoJTACBoard(t)
	pic := &fakePicture{}
	// intn always 0: the first JTAC with a free target, Hitman 1-1.
	if got := cmd.Response("Command, Raider 11, request tasking", "Raider 11", "Command"); !strings.Contains(got, "contact Hitman one one on six one") {
		t.Fatalf("first handoff = %q", got)
	}
	if got := cmd.Response("Command, Raider 11, copy", "Raider 11", "Command"); got != "Raider 11, Command, switch Hitman one one, good hunting." {
		t.Errorf("readback = %q", got)
	}
	if got := kuban.JTACResponse("Hitman 1-1, Raider 11, checking in", "Raider 11", hitman, pic); !strings.Contains(got, "target 1,") {
		t.Fatalf("Hitman 1-1 brief = %q", got)
	}
	// Coming back for more moves the flight to the other sector and frees its
	// Kuban target.
	if got := cmd.Response("Command, Raider 11, request tasking", "Raider 11", "Command"); !strings.Contains(got, "contact Hitman two one on six two") {
		t.Fatalf("second handoff = %q, want Hitman 2-1", got)
	}
	if got := cmd.Response("Command, Raider 11, copy", "Raider 11", "Command"); got != "Raider 11, Command, switch Hitman two one, good hunting." {
		t.Errorf("second readback = %q", got)
	}
	if _, ok := kuban.flights["raider 11"]; ok {
		t.Error("Raider 11 still holds a Kuban Valley target after moving to Hitman 2-1")
	}
	got := cherkessk.JTACResponse("Hitman 2-1, Raider 11, checking in", "Raider 11", "Hitman two one", pic)
	if !strings.HasPrefix(got, "Raider 11, Hitman two one, target 4, Fuel Depot. line 1, IP Indigo.") {
		t.Errorf("Hitman 2-1 brief = %q", got)
	}
	// Checking straight in on 62.000 without Command still gets a Cherkessk card.
	if got := cherkessk.JTACResponse("Hitman 2-1, Venom 21, checking in", "Venom 21", "Hitman two one", pic); !strings.Contains(got, "target 5, Command Post") {
		t.Errorf("direct check-in = %q, want target 5", got)
	}
}

// A sector with every target held sends the next flight to the other JTAC.
func TestTwoJTACsFullSectorGoesToOther(t *testing.T) {
	cmd, kuban, _ := newTwoJTACBoard(t)
	pic := &fakePicture{}
	for _, cs := range []string{"Raider 11", "Raider 12", "Raider 13"} {
		kuban.JTACResponse("Hitman 1-1, "+cs+", checking in", cs, hitman, pic)
	}
	if got := cmd.Response("Command, Venom 21, request tasking", "Venom 21", "Command"); !strings.Contains(got, "Hitman two one") {
		t.Errorf("handoff with Kuban Valley full = %q, want Hitman 2-1", got)
	}
}

func TestJTACCallsignTwoOne(t *testing.T) {
	for _, in := range []string{"Hitman 2-1, Raider 11, checking in", "Hitman two one, Raider 11, IP inbound"} {
		if got := jtacCallsign(in); got != "Raider 11" {
			t.Errorf("jtacCallsign(%q) = %q", in, got)
		}
	}
}

func TestJTACWhisperPrompt(t *testing.T) {
	got := jtacWhisperPrompt("Hitman-2-1", sectorTargets(caucasusTaskingTargets, "Cherkessk"))
	if !strings.HasPrefix(got, "Hitman 2-1, Hitman 1-1, Raider,") || !strings.HasSuffix(got, "request BDA, target destroyed, off station, winchester, Indigo, Javelin") {
		t.Errorf("prompt = %q", got)
	}
}

// 2026-11-11 (Raider 302): an in call while still lining up, far out and off
// the attack heading, is cleared hot; the watch only judges the heading inside
// jtacWatchHdgNm. Inside that range an off-heading in call is still refused.
func TestJTACInCallFarOutLooseHeading(t *testing.T) {
	b, _ := newJTACBoard(t)
	tgt := caucasusTaskingTargets[0]
	pic := &fakePicture{}
	b.JTACResponse("Hitman, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b, "Raider 11", pic)
	pic.place(tgt.TgtPos, 163, 11, 61) // 11 nm out, 90 deg off
	if got := b.JTACResponse("Hitman, Raider 11, in from the south", "Raider 11", hitman, pic); !strings.Contains(got, "cleared hot") {
		t.Errorf("far-out in call = %q, want cleared hot", got)
	}
	b2, _ := newJTACBoard(t)
	b2.JTACResponse("Hitman, Raider 11, checking in", "Raider 11", hitman, pic)
	readBackAll(b2, "Raider 11", pic)
	pic.place(tgt.TgtPos, 90, 4, 270)
	if got := b2.JTACResponse("Hitman, Raider 11, in from the east", "Raider 11", hitman, pic); !strings.Contains(got, "abort") {
		t.Errorf("close in call off the heading = %q, want abort", got)
	}
}

// readBackAll gives the three correct readbacks of the flight's 9-line.
func readBackAll(b *taskingBoard, cs string, pic jtacPicture) {
	cur := b.flights[strings.ToLower(cs)]
	t := b.targets[cur.target]
	d := nineData(t)
	b.JTACResponse(fmt.Sprintf("Hitman, %s, IP %s, heading %03d", cs, t.IP, t.RunIn), cs, hitman, pic)
	b.JTACResponse(fmt.Sprintf("Hitman, %s, elevation %d, location %s", cs, t.ElevFt, d.Grid), cs, hitman, pic)
	b.JTACResponse("Hitman, "+cs+", copy", cs, hitman, pic)
}

// Check-in asks ordnance and playtime first; the answer releases the 9-line.
func TestJTACCheckInAsksOrdnancePlaytime(t *testing.T) {
	b, _ := newJTACBoard(t)
	b.askLoad = true
	pic := &fakePicture{}
	r := b.JTACResponse("Hitman one one, Raider three oh two, checking in", "Raider 302", hitman, pic)
	if !strings.Contains(strings.ToLower(r), "ordnance and playtime") || strings.Contains(strings.ToLower(r), "target") {
		t.Fatalf("check-in should ask ordnance + playtime, got %q", r)
	}
	// A second check-in call before the answer asks again, no 9-line.
	r = b.JTACResponse("Hitman, Raider 302, checking in", "Raider 302", hitman, pic)
	if !strings.Contains(strings.ToLower(r), "ordnance and playtime") {
		t.Fatalf("repeat check-in should re-ask, got %q", r)
	}
	r = b.JTACResponse("Raider 302, four GBU-12, thirty minutes playtime", "Raider 302", hitman, pic)
	if !strings.Contains(strings.ToLower(r), "target") || !strings.Contains(strings.ToLower(r), "copy ordnance and playtime") {
		t.Fatalf("answer should release the 9-line, got %q", r)
	}
	// Asked once per flight: a later check-in goes straight to tasking.
	r = b.JTACResponse("Raider 302, request tasking", "Raider 302", hitman, pic)
	if strings.Contains(strings.ToLower(r), "ordnance and playtime") {
		t.Fatalf("should not ask twice, got %q", r)
	}
}
