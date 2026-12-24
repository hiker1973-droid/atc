package main

import (
	"strings"
	"testing"
	"time"
)

func testTanker() *tankerNet {
	tn := newTankerNet("Texaco one one", func() int { return 13 }, func() int { return 336 })
	at := time.Date(2026, 10, 18, 20, 0, 0, 0, time.UTC)
	tn.now = func() time.Time { return at }
	tn.pick = func(o [3]string) string { return o[0] }
	return tn
}

// The three check-out send-offs (operator 2026-10-19, one "stay classy Raider").
func TestTankerCheckOutVariations(t *testing.T) {
	want := []string{
		"Raider 302, Texaco, copy, cleared to depart. Fortuna super te, Viking.",
		"Raider 302, Texaco, cleared to depart. Stay classy, Raider.",
		"Raider 302, Texaco, copy, cleared to depart. Fara í víking.",
	}
	for i, w := range want {
		tn := testTanker()
		tn.pick = func(o [3]string) string { return o[i] }
		call := "Texaco 3-1, Raider 302, checking out, pushing 282."
		if got := tn.Response(call, tankerCallsign(call)); got != w {
			t.Errorf("version %d: got %q, want %q", i, got, w)
		}
	}
}

func TestTankerCallsign(t *testing.T) {
	for in, want := range map[string]string{
		"Texaco 1-1, Raider 302, one Hornet, 15 miles, intent to refuel.":                               "Raider 302",
		"Texaco 11 Raider 302 request 5.0":                                                              "Raider 302",
		"Texaco one one, Raider 3-1-2, one mile trail.":                                                 "Raider 312",
		"Raider 302, established.":                                                                      "Raider 302",
		"Texaco, Raider 302 refuel complete.":                                                           "Raider 302",
		"Texaco 1, Knight 1-1, flight of 2, 15 mile initial for port observation with intent to refuel": "Knight 11",
		"Knight 1-3, moving to starboard basket":                                                        "Knight 13",
		"Knight 1-3 satisfied, moving to starboard reform":                                              "Knight 13",
		"Texaco 1, Knight 1-1, checking out, resuming navigation, pushing 282":                          "Knight 11",
		"Texaco 3-1, Raider 302, 15 mile initial, intent to refuel.":                                    "Raider 302",
		"Texaco three one, Raider 3-0-2, comm check.":                                                   "Raider 302",
		"Texaco 31 Raider 302 request 5.0":                                                              "Raider 302",
	} {
		if got := tankerCallsign(in); got != want {
			t.Errorf("%q: callsign %q, want %q", in, got, want)
		}
	}
}

func TestTankerAmount(t *testing.T) {
	for in, want := range map[string]int{
		"raider 302, request 5.0":                                5000,
		"raider 302 request five point oh":                       5000,
		"raider 302, 5000 pounds":                                5000,
		"raider 302 request 5 thousand":                          5000,
		"raider 302, request 2.5":                                2500,
		"raider 302, request full":                               -1,
		"raider 302, top off":                                    -1,
		"raider 302, one mile trail":                             0,
		"texaco 1-1, raider 302, 15 miles":                       0,
		"raider 302 one hornet 15 miles requesting 4,000 pounds": 4000,
		"texaco 1, knight 1-1, flight of 2, 15 mile initial for port observation with intent to refuel": 0,
	} {
		if got := tankerAmount(in); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
}

func runTanker(t *testing.T, tn *tankerNet, steps []struct{ call, want string }) {
	t.Helper()
	for _, s := range steps {
		if got := tn.Response(s.call, tankerCallsign(s.call)); got != s.want {
			t.Errorf("%q:\n got %q\nwant %q", s.call, got, s.want)
		}
	}
}

// The vSFG-7 AAR procedure's comms table, a flight of two, plus the
// operator's "how much do you request?".
func TestTankerProcedureFlow(t *testing.T) {
	tn := testTanker()
	runTanker(t, tn, []struct{ call, want string }{
		{"Texaco 1, Knight 1-1, flight of 2, 15 mile initial for port observation with intent to refuel",
			"Knight 11, Texaco one one, cleared port observation, one three thousand, velocity three three six. How much do you request?"},
		{"Knight 1-1, request 5.0", "Knight 11, Texaco, you are cleared for five thousand pounds."},
		{"Texaco 1, Knight 1-1, flight of 2, 1 mile trail for port observation", "Knight 11, Texaco, continue port observation."},
		{"Texaco 1, Knight 1-1, established port observation", "Knight 11, Texaco, copy. Port and starboard baskets open."},
		{"Knight 1-1, moving to port basket", "Knight 11, Texaco, cleared port basket."},
		{"Knight 1-3, moving to starboard basket", "Knight 13, Texaco, cleared starboard basket."},
		{"Knight 1-3, established starboard basket", "Knight 13, Texaco, copy, call ready pre-contact."},
		{"Knight 1-3, satisfied, moving to starboard reform", "Knight 13, Texaco, cleared starboard reform."},
		{"Knight 1-3, established starboard reform", "Knight 13, Texaco, copy."},
		{"Knight 1-1, satisfied, moving to starboard reform", "Knight 11, Texaco, cleared starboard reform."},
		{"Knight 1-1, established starboard reform", "Knight 11, Texaco, copy."},
		{"Texaco 1, Knight 1-1, checking out, resuming navigation, pushing 282",
			"Knight 11, Texaco, copy, cleared to depart. Fortuna super te, Viking."},
	})
	if f := tn.flights["Knight 11"]; f != nil {
		t.Errorf("lead still on the tanker after checking out: %+v", f)
	}
}

// The operator's 16 Oct wording still works.
func TestTankerOperatorFlow(t *testing.T) {
	tn := testTanker()
	runTanker(t, tn, []struct{ call, want string }{
		{"Texaco 1-1, Raider 302, one Hornet, 15 miles, intent to refuel.",
			"Raider 302, Texaco one one, cleared port observation, one three thousand, velocity three three six. How much do you request?"},
		{"Texaco, Raider 302, request 5.0.", "Raider 302, Texaco, you are cleared for five thousand pounds."},
		{"Raider 302, one mile trail.", "Raider 302, Texaco, continue port observation."},
		{"Raider 302, established.", "Raider 302, Texaco, copy. Port and starboard baskets open."},
		{"Raider 302, ready pre-contact.", "Raider 302, Texaco, cleared contact port basket."},
		{"Texaco, Raider 302, refuel complete.", "Raider 302, Texaco, cleared starboard reform."},
		{"Texaco, Raider 302, departing.", "Raider 302, Texaco, copy, cleared to depart. Fortuna super te, Viking."},
	})
}

// One jet per basket: a taken basket gets a standby and the open one.
func TestTankerBaskets(t *testing.T) {
	tn := testTanker()
	for _, cs := range []string{"Raider 302", "Raider 312", "Raider 303"} {
		tn.Response("Texaco 1-1, "+cs+", intent to refuel, request 4.0", cs)
	}
	if got := tn.Response("Raider 302, moving to port basket", "Raider 302"); !strings.HasSuffix(got, "cleared port basket.") {
		t.Errorf("first: %q", got)
	}
	if got := tn.Response("Raider 312, moving to port basket", "Raider 312"); !strings.Contains(got, "standby, port basket occupied. Starboard basket open.") {
		t.Errorf("taken: %q", got)
	}
	if got := tn.Response("Raider 312, moving to the basket", "Raider 312"); !strings.HasSuffix(got, "cleared starboard basket.") {
		t.Errorf("open one: %q", got)
	}
	if got := tn.Response("Raider 303, established port observation", "Raider 303"); !strings.Contains(got, "both baskets occupied") {
		t.Errorf("both taken: %q", got)
	}
	tn.Response("Raider 302, satisfied, moving to starboard reform", "Raider 302")
	if got := tn.Response("Raider 303, moving to port basket", "Raider 303"); !strings.HasSuffix(got, "cleared port basket.") {
		t.Errorf("freed: %q", got)
	}
}

// Check-in with the give in one call, and an unknown station.
func TestTankerShortcuts(t *testing.T) {
	tn := testTanker()
	got := tn.Response("Texaco 1-1, Raider 302, intent to refuel, request 6.0", "Raider 302")
	if !strings.HasSuffix(got, "velocity three three six. You are cleared for six thousand pounds.") {
		t.Errorf("combined: %q", got)
	}
	if got := tn.Response("Texaco 1-1, say again", ""); !strings.Contains(got, "say again your callsign") {
		t.Errorf("no callsign: %q", got)
	}
}

// Day 2026-10-19: a ramp comm check got "cleared port observation", and two
// mid-flow comm checks got nothing.
func TestTankerRadioCheck(t *testing.T) {
	tn := testTanker()
	runTanker(t, tn, []struct{ call, want string }{
		{"Texaco 1-1, Raider 3-0-2, com check.", "Raider 302, Texaco one one, loud and clear."},
		{"Texaco 1-1, Raider 302, 15 mile initial, intent to refuel",
			"Raider 302, Texaco one one, cleared port observation, one three thousand, velocity three three six. How much do you request?"},
		{"Texaco 1-1, Raider 302, request 5,000 pounds.", "Raider 302, Texaco, you are cleared for five thousand pounds."},
		{"Texaco 11, Raider 302, comm check.", "Raider 302, Texaco one one, loud and clear."},
		{"Raider 302, 1 mile trail for port observation", "Raider 302, Texaco, continue port observation."},
	})
}

// Day 2026-10-19 19:35-19:41, Raider 302 on Texaco 3-1: "one flight of F-18"
// was taken as the callsign, "establish portside", the bare "Ready
// pre-contact.", "establish starboard side" and "moving on (to) mission"
// were misses.
func TestTankerDay1019Flow(t *testing.T) {
	tn := testTanker()
	tn.Spoken, tn.Short = "Texaco three one", "Texaco"
	runTanker(t, tn, []struct{ call, want string }{
		{"Texaco 3-1, one flight of F-18, Raider 302, 15-mile trail, intent to refuel.",
			"Raider 302, Texaco three one, cleared port observation, one three thousand, velocity three three six. How much do you request?"},
		{"Texaco 31, Raider 302, request 3,000 pounds.", "Raider 302, Texaco, you are cleared for three thousand pounds."},
		{"Texaco 31, Raider 302, one-mile trail for portside observation.", "Raider 302, Texaco, continue port observation."},
		{"Texaco 31, Raider 302, establish portside.", "Raider 302, Texaco, copy. Port and starboard baskets open."},
		{"Texaco 3-1, Raider 302 passing behind for portside basket.", "Raider 302, Texaco, cleared port basket."},
		{"Ready pre-contact.", "Raider 302, Texaco, cleared contact port basket."},
		{"Texaco 31, Raider 302 satisfied, moving to starboard side reform.", "Raider 302, Texaco, cleared starboard reform."},
		{"Texaco 3-1, Raider 302, establish starboard side.", "Raider 302, Texaco, copy."},
		{"Texaco 3-1, Raider 302 moving on mission.", "Raider 302, Texaco, copy, cleared to depart. Fortuna super te, Viking."},
	})
	// Nobody on the tanker now: a bare call with no callsign is not answered.
	if got := tn.Response("Ready pre-contact.", tankerCallsign("Ready pre-contact.")); got != "" {
		t.Errorf("no jet on the tanker: %q", got)
	}
	call := "Texaco 3-1, Raider 3-0-2, moving on to mission."
	if got := tankerCallsign(call); got != "Raider 302" {
		t.Errorf("callsign %q", got)
	}
	tn.Response("Texaco 3-1, Raider 302, intent to refuel", "Raider 302")
	if got := tn.Response(call, "Raider 302"); !strings.Contains(got, "cleared to depart") {
		t.Errorf("moving on to mission: %q", got)
	}
}

// The Shells and Texaco 2-1 (operator 2026-10-22: "we need to add 2 Shells for
// 16's and Texaco 2-1 for 18's"), each from one --tanker-net.
func TestParseTankerNet(t *testing.T) {
	cfg, err := parseTankerNet("253.1/Shell-1-1/22/288/boom/charlie")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.FreqMHz != 253.1 || cfg.Name != "Shell-1-1" || cfg.Spoken != "Shell one one" || cfg.Tacview != "Shell 1-1" ||
		cfg.Angels != 22 || cfg.KIAS != 288 || !cfg.Boom || cfg.Voice.eleven.ID != elCharlie {
		t.Errorf("Shell 1-1: %+v", cfg)
	}
	cfg, err = parseTankerNet("252.2/Texaco-2-1/24/265/basket/hank")
	if err != nil || cfg.Spoken != "Texaco two one" || cfg.Tacview != "Texaco 2-1" || cfg.Boom || cfg.Voice.eleven.ID != elHank {
		t.Errorf("Texaco 2-1: %+v %v", cfg, err)
	}
	for _, bad := range []string{"253.1/Shell-1-1/22/288/boom", "x/Shell-1-1/22/288/boom/charlie", "253.1/Shell-1-1/22/288/probe/charlie"} {
		if _, err := parseTankerNet(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func TestTankerCallsignShellTexaco21(t *testing.T) {
	for in, want := range map[string]string{
		"Shell 1-1, Venom 1-1, flight of 2, 15 mile initial for port observation with intent to refuel": "Venom 11",
		"Shell one one, Venom 2-1, comm check.":                                                         "Venom 21",
		"Shell 2-1 Venom 212 request 5.0":                                                               "Venom 212",
		"Texaco 2-1, Raider 302, 15 mile initial, intent to refuel.":                                    "Raider 302",
		"Texaco two one, Raider 3-0-2, comm check.":                                                     "Raider 302",
	} {
		if got := tankerCallsign(in); got != want {
			t.Errorf("%q: callsign %q, want %q", in, got, want)
		}
	}
}

// A boom takes one jet at a time; the flow is otherwise the baskets' flow.
func TestTankerBoomFlow(t *testing.T) {
	tn := newTankerNet("Shell one one", func() int { return 22 }, func() int { return 288 })
	tn.boom = true
	at := time.Date(2026, 10, 22, 20, 0, 0, 0, time.UTC)
	tn.now = func() time.Time { return at }
	tn.pick = func(o [3]string) string { return o[0] }
	runTanker(t, tn, []struct{ call, want string }{
		{"Shell 1-1, Venom 1-1, flight of 2, 15 mile initial for port observation with intent to refuel",
			"Venom 11, Shell one one, cleared port observation, two two thousand, velocity two eight eight. How much do you request?"},
		{"Venom 1-1, request 5.0", "Venom 11, Shell, you are cleared for five thousand pounds."},
		{"Venom 1-1, established port observation", "Venom 11, Shell, copy. Boom open."},
		{"Venom 1-1, moving to the boom", "Venom 11, Shell, cleared to the boom."},
		{"Venom 1-2, established port observation", "Venom 12, Shell, copy, boom occupied. Hold port observation."},
		{"Venom 1-2, moving to the boom", "Venom 12, Shell, standby, boom occupied. Hold port observation."},
		{"Venom 1-1, established pre-contact", "Venom 11, Shell, copy, call ready pre-contact."},
		{"Venom 1-1, satisfied, moving to starboard reform", "Venom 11, Shell, cleared starboard reform."},
		{"Venom 1-2, moving to pre-contact", "Venom 12, Shell, cleared to the boom."},
		{"Shell, Venom 1-1, checking out, resuming navigation, pushing 282",
			"Venom 11, Shell, copy, cleared to depart. Fortuna super te, Viking."},
	})
}

// Kola 2026-11-24, Raider 302 on Texaco 3-1: "one flight F-18 Raider 302" (no
// comma) swallowed the callsign, and the DCS tanker's own calls got "say again
// your callsign".
func TestTankerKola1124(t *testing.T) {
	for in, want := range map[string]string{
		"Texaco 3-1, one flight F-18 Raider 302, 30 miles out, intent to refuel.": "Raider 302",
		"Texaco 3-1, one flight of F-18, Raider 302, 30 miles out.":               "Raider 302",
		"Texaco 3-1, one flight F-18, Raider 302, 30 miles out.":                  "Raider 302",
		"Texaco 3-1, two Hornets Raider 302, 15 miles, intent to refuel.":         "Raider 302",
	} {
		if got := tankerCallsign(in); got != want {
			t.Errorf("%q: callsign %q want %q", in, got, want)
		}
	}
	tn := testTanker()
	for _, c := range []string{"Texaco 1-1 ready pre-contact.", "Texaco 1-1, move in behind for portside basket."} {
		if got := tn.Response(c, tankerCallsign(c)); got != "" {
			t.Errorf("%q: tanker's own call answered: %q", c, got)
		}
	}
}

// Kola 2026-11-24: "Shell 31" for Texaco 3-1 was dropped, and "Raider 3-0" (Raider
// 302 clipped) was answered as "Raider 30".
func TestTankerShellAndClippedCallsign(t *testing.T) {
	tn := testTanker() // Texaco
	got := tn.fixAddress("Shell 31, one flight F-18 Raider 302, 36-mile initial, intent to refuel.")
	if !strings.HasPrefix(got, "Texaco 31,") {
		t.Fatalf("address: %q", got)
	}
	if tn.fixAddress("Texaco 3-1, Raider 302") != "Texaco 3-1, Raider 302" {
		t.Error("own name changed")
	}
	if r := tn.Response(got, tankerCallsign(got)); !strings.HasPrefix(r, "Raider 302, Texaco") {
		t.Errorf("check-in: %q", r)
	}
	call := "Texaco 3-1, Raider 3-0, request 6,000 pounds."
	if r := tn.Response(call, tankerCallsign(call)); !strings.HasPrefix(r, "Raider 302, Texaco") {
		t.Errorf("clipped callsign: %q", r)
	}
	// A different jet that fits nothing keeps its callsign.
	call = "Texaco 3-1, Raider 55, request 6,000 pounds."
	if r := tn.Response(call, tankerCallsign(call)); strings.HasPrefix(r, "Raider 302") {
		t.Errorf("wrongly merged: %q", r)
	}
}

// Foothold 2026-12-17 19:23: "sliding under for starboard side hose" was cleared
// to the port basket; "side" between the side and the hose lost the side.
func TestTankerSideWordBetween(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"Raider 310, sliding under for starboard side hose", "cleared starboard basket."},
		{"Raider 310, moving to portside basket", "cleared port basket."},
		{"Raider 310, moving to port side drogue", "cleared port basket."},
	} {
		tn := testTanker()
		tn.Response("Texaco 1-1, Raider 310, intent to refuel, request 4.0", "Raider 310")
		if got := tn.Response(c.text, "Raider 310"); !strings.HasSuffix(got, c.want) {
			t.Errorf("%q: got %q, want ...%q", c.text, got, c.want)
		}
	}
}

// Operator 2026-12-24: "full give" in answer to "how much do you request?" is
// answered "copy full give", on the baskets and the boom.
func TestTankerFullGive(t *testing.T) {
	for _, boom := range []bool{false, true} {
		for _, call := range []string{
			"Raider 302, full give.",
			"Raider 302 full give",
			"Texaco 1-1, Raider 302, requesting full give.",
			"Texaco 1-1, Raider 302, request full.",
		} {
			tn := testTanker()
			tn.boom = boom
			tn.Response("Texaco 1-1, Raider 302, 15 mile initial, intent to refuel", "Raider 302")
			runTanker(t, tn, []struct{ call, want string }{{call, "Raider 302, Texaco, copy full give."}})
		}
	}
	tn := testTanker()
	got := tn.Response("Texaco 1-1, Raider 302, intent to refuel, full give", "Raider 302")
	if !strings.HasSuffix(got, "velocity three three six. Copy full give.") {
		t.Errorf("combined: %q", got)
	}
}
