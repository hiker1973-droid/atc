package controller

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/airfield"
)

// Raider 302 at Ramstein, 2026-12-30 13:57:53: "holding short 27" behind HAWG
// 2-2, 2-3 and 2-4 was answered "line up and wait" and cleared 18 s later. The
// recording must give number four, and a clearance only once the last has gone.
func TestDepartureLineRamsteinReplay(t *testing.T) {
	f, err := os.Open("testdata/ramstein_20261230.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ctx := context.Background()
	c := NewATCController("Ramstein Tower", airfield.ETAR)
	c.SetDepartureLine(true)
	c.airfieldState.ActiveRunway = "27"
	var sent []string
	c.SetTransmitFn(func(_ context.Context, text string) { sent = append(sent, text) })

	const callAt = 672
	called, clearedAt, last := false, 0, 0
	for sc := bufio.NewScanner(f); sc.Scan(); {
		p := strings.Split(sc.Text(), ",")
		if len(p) != 6 {
			continue
		}
		var at int
		var lon, lat, alt float64
		fmt.Sscan(p[0], &at)
		fmt.Sscan(p[3], &lon)
		fmt.Sscan(p[4], &lat)
		fmt.Sscan(p[5], &alt)
		if at != last {
			if !called && at >= callAt {
				called = true
				c.HandleRequest(ctx, ParseIntent("Ramstein Departure, Raider 302 holding short 27.", "Ramstein Tower"))
				if len(sent) != 1 || !strings.Contains(sent[0], "number four") || !strings.Contains(sent[0], "flight of three A-10s, Hawg two two, ahead of you") {
					t.Fatalf("want number four behind three A-10s, got %q", sent)
				}
			}
			if called && clearedAt == 0 {
				c.checkConflicts(ctx)
				if len(sent) > 1 {
					clearedAt = last
				}
			}
			last = at
		}
		c.UpdateAnyPosition(p[1], p[2], "Air+FixedWing", lon, lat, alt, 0, 0, 0)
	}
	// HAWG 2-4 rolls at ~770 s and is off the ground by ~805 s.
	if clearedAt < 785 || clearedAt > 815 {
		t.Fatalf("cleared at %d s, want once HAWG 2-4 is airborne (~800 s): %q", clearedAt, sent)
	}
	if len(sent) != 2 || !strings.Contains(sent[1], "Raider 302") || !strings.Contains(sent[1], "airborne") {
		t.Fatalf("want one takeoff clearance, got %q", sent)
	}
}

// lineController: runway 27, threshold at the origin, rolling west for 1.5 nm.
func lineController(t *testing.T) (*ATCController, *[]string) {
	t.Helper()
	c, sent := proactiveController(t)
	e, lat := offsetNm(0, 0)
	w, _ := offsetNm(0, -1.5)
	c.airfieldState.Airfield.RunwayPairs = []airfield.RunwayPair{{
		Primary:    airfield.Runway{Designator: "09", MagneticHeading: 90, ThresholdLatLon: orb.Point{w, lat}},
		Reciprocal: airfield.Runway{Designator: "27", MagneticHeading: 270, ThresholdLatLon: orb.Point{e, lat}},
	}}
	c.airfieldState.Airfield.RunwaySurveyed = true
	c.airfieldState.ActiveRunway = "27"
	c.SetDepartureLine(true)
	return c, sent
}

// taxiTo moves a contact there from 0.1 nm north, so it counts as moving.
func taxiTo(c *ATCController, cs, name, objType string, north, east float64) {
	for _, n := range []float64{north + 0.1, north} {
		lon, lat := offsetNm(n, east)
		c.UpdateAnyPosition(cs, name, objType, lon, lat, testFieldElevFt+6, 0, 0, 0)
	}
}

func TestDepartureLine(t *testing.T) {
	const air = "Air+FixedWing"
	cases := []struct {
		name  string
		setup func(c *ATCController)
		want  string // in the reply; "" = not held
	}{
		{"nobody else", func(c *ATCController) {}, ""},
		{"AI ahead", func(c *ATCController) { taxiTo(c, "HAWG 1-1", "A-10A", air, 0.05, 0) }, "number two"},
		{"AI behind", func(c *ATCController) { taxiTo(c, "HAWG 1-1", "A-10A", air, 0.2, 0) }, ""},
		{"mixed types", func(c *ATCController) {
			taxiTo(c, "HAWG 1-1", "A-10A", air, 0.05, 0)
			taxiTo(c, "COLT 1-1", "F-15C", air, 0.03, 0)
		}, "one F-15, Colt one one, and one A-10, Hawg one one, ahead of you"},
		{"rolling on the runway", func(c *ATCController) { taxiTo(c, "HAWG 1-1", "A-10A", air, 0, -0.8) }, "one A-10, Hawg one one, on the runway"},
		{"one rolling, one in line", func(c *ATCController) {
			taxiTo(c, "HAWG 1-1", "A-10A", air, 0, -0.8)
			taxiTo(c, "HAWG 1-2", "A-10A", air, 0.05, 0)
		}, "number two"},
		{"waiting still at the hold, no updates for a minute", func(c *ATCController) {
			taxiTo(c, "HAWG 1-1", "A-10A", air, 0.05, 0)
			c.allPositions["HAWG 1-1"].UpdatedAt = time.Now().Add(-time.Minute)
		}, "number two"},
		{"parked alert jet near the hold", func(c *ATCController) {
			lon, lat := offsetNm(0.05, 0)
			c.UpdateAnyPosition("COLT 1-1", "F-15C", air, lon, lat, testFieldElevFt, 0, 0, 0)
		}, ""},
		{"stuck for too long", func(c *ATCController) {
			taxiTo(c, "HAWG 1-1", "A-10A", air, 0.05, 0)
			c.allPositions["HAWG 1-1"].MovedAt = time.Now().Add(-lineIdle - time.Second)
		}, ""},
		{"despawned", func(c *ATCController) {
			taxiTo(c, "HAWG 1-1", "A-10A", air, 0.05, 0)
			c.MarkGone("HAWG 1-1")
		}, ""},
		{"airborne overhead the threshold", func(c *ATCController) {
			taxiTo(c, "HAWG 1-1", "A-10A", air, 0, -0.5)
			c.allPositions["HAWG 1-1"].AltFt = testFieldElevFt + 500
		}, ""},
		{"helicopter by the hold", func(c *ATCController) { taxiTo(c, "DUSTOFF 1-1", "UH-1H", "Air+Rotorcraft", 0.05, 0) }, ""},
		{"feed down", func(c *ATCController) {
			taxiTo(c, "HAWG 1-1", "A-10A", air, 0.05, 0)
			c.lastFeedAt = time.Now().Add(-time.Minute)
		}, ""},
		{"unsurveyed field", func(c *ATCController) {
			taxiTo(c, "HAWG 1-1", "A-10A", air, 0.05, 0)
			c.airfieldState.Airfield.RunwaySurveyed = false
		}, ""},
		{"switched off", func(c *ATCController) {
			taxiTo(c, "HAWG 1-1", "A-10A", air, 0.05, 0)
			c.SetDepartureLine(false)
		}, ""},
	}
	for _, tc := range cases {
		for _, call := range []string{"holding short runway 27", "ready for takeoff"} {
			t.Run(tc.name+"/"+call, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				c, sent := lineController(t)
				taxiTo(c, "Raider 11", "FA-18C_hornet", air, 0.12, 0)
				tc.setup(c)
				c.HandleRequest(ctx, ParseIntent("Test Tower, Raider 11, "+call, "Test Tower"))
				if len(*sent) != 1 {
					t.Fatalf("want one reply, got %q", *sent)
				}
				got := (*sent)[0]
				if held := strings.Contains(got, "hold short"); held != (tc.want != "") || !strings.Contains(got, tc.want) {
					t.Fatalf("want %q, got %q", tc.want, got)
				}
			})
		}
	}
}

// Two players at the hold who called in the "wrong" order must not wait for
// each other: the tower's own queue sequences jets that are on the radio.
func TestDepartureLineTwoPlayersNoDeadlock(t *testing.T) {
	ctx := context.Background()
	c, sent := lineController(t)
	taxiTo(c, "HAWG 1-1", "A-10A", "Air+FixedWing", 0.03, 0)
	taxiTo(c, "Raider 11", "FA-18C_hornet", "Air+FixedWing", 0.15, 0)
	taxiTo(c, "Raider 12", "FA-18C_hornet", "Air+FixedWing", 0.08, 0)
	c.HandleRequest(ctx, ParseIntent("Test Tower, Raider 11, holding short runway 27", "Test Tower"))
	c.HandleRequest(ctx, ParseIntent("Test Tower, Raider 12, holding short runway 27", "Test Tower"))
	c.checkConflicts(ctx)
	if len(*sent) != 2 {
		t.Fatalf("want both held, got %q", *sent)
	}
	c.MarkGone("HAWG 1-1")
	c.checkConflicts(ctx)
	if len(*sent) != 3 || !strings.Contains((*sent)[2], "airborne") {
		t.Fatalf("want a clearance once the A-10 has gone, got %q", *sent)
	}
}

func TestDescribeLine(t *testing.T) {
	mk := func(pairs ...string) (out []lineTraffic) {
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, lineTraffic{callsign: pairs[i], objName: pairs[i+1]})
		}
		return out
	}
	for _, tc := range []struct {
		want string
		line []lineTraffic
	}{
		{"flight of three A-10s, Hawg one two", mk("HAWG 1-2", "A-10A", "HAWG 1-3", "A-10A", "HAWG 1-4", "A-10A")},
		{"one A-10, Hawg two four", mk("HAWG 2-4", "A-10A")},
		{"one F-18, Raider three zero two", mk("Raider 302", "FA-18C_hornet")},
		{"flight of two A-10s, Hawg two one, and one A-10, Hawg three one", mk("HAWG 2-1", "A-10A", "HAWG 2-2", "A-10A", "HAWG 3-1", "A-10A")},
		{"two aircraft", mk("RED SU-27 CAP-1", "Su-27", "RED SU-27 CAP-2", "Su-27")},
		{"three aircraft, follow Ford one one", mk("HAWG 1-1", "A-10A", "COLT 1-1", "F-15C", "FORD 1-1", "F-16C_50")},
	} {
		if got := describeLine(tc.line); got != tc.want {
			t.Errorf("want %q, got %q", tc.want, got)
		}
	}
}
