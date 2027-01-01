package controller

import (
	"bufio"
	"fmt"
	"github.com/paulmach/orb"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
)

// ramsteinReplay feeds the 2026-12-30 recording, calling step after each frame.
func ramsteinReplay(t *testing.T, c *ATCController, step func(at int)) {
	t.Helper()
	f, err := os.Open("testdata/ramstein_20261230.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	last := 0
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
			if last > 0 {
				step(last)
			}
			last = at
		}
		c.UpdateAnyPosition(p[1], p[2], "Air+FixedWing", lon, lat, alt, 0, 0, 0)
	}
	step(last)
}

func TestAICallsRamsteinReplay(t *testing.T) {
	for _, player := range []bool{true, false} {
		c := NewATCController("Ramstein Tower", airfield.ETAR)
		c.airfieldState.ActiveRunway = "27"
		if player {
			c.MarkPlayer("Raider 302")
		}
		var got []string
		var calls []AICall
		ramsteinReplay(t, c, func(at int) {
			for _, a := range c.PollAICalls(time.Now()) {
				t.Logf("%d s: %+v", at, a)
				got = append(got, string(a.Kind)+" "+a.Callsign)
				calls = append(calls, a)
			}
		})
		want := []string{"taxi HAWG 2-1", "taxi HAWG 3-1", "ready HAWG 3-1", "airborne HAWG 3-1", "ready HAWG 2-1",
			"clear HAWG 3-2", "airborne HAWG 2-1", "clear HAWG 2-4"}
		angels := 3 // HAWG 3 leads, then the next number up
		for _, a := range calls {
			if a.Kind == AIAirborne {
				if a.Clear || a.Angels != angels { // wingmen still to go
					t.Errorf("airborne call, want angels %d: %+v", angels, a)
				}
				angels++
			}
		}
		if !player {
			want = nil // nobody there to hear it
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("player %v: want %q, got %q", player, want, got)
		}
	}
}

func TestAICalls(t *testing.T) {
	const air = "Air+FixedWing"
	poll := func(c *ATCController) (out []string) {
		for _, a := range c.PollAICalls(time.Now()) {
			out = append(out, fmt.Sprintf("%s %s %d %v", a.Kind, a.Spoken, a.Size, a.Follow))
		}
		return out
	}
	setup := func(t *testing.T) *ATCController {
		c, _ := lineController(t)
		c.MarkPlayer("Raider 11")
		taxiTo(c, "Raider 11", "FA-18C_hornet", air, 0.6, 0)
		return c
	}
	eq := func(t *testing.T, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) || strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("want %q, got %q", want, got)
		}
	}
	t.Run("one sortie, each call once", func(t *testing.T) {
		c := setup(t)
		taxiTo(c, "COLT 1-1", "F-15C", air, 0.5, 0)
		taxiTo(c, "COLT 1-2", "F-15C", air, 0.55, 0)
		eq(t, poll(c), "taxi Colt one one 2 false")
		eq(t, poll(c))
		taxiTo(c, "COLT 1-1", "F-15C", air, 0.1, 0)
		eq(t, poll(c), "ready Colt one one 2 false")
		taxiTo(c, "COLT 1-1", "F-15C", air, 0, -0.5) // rolling
		eq(t, poll(c))
		c.allPositions["COLT 1-1"].AltFt = testFieldElevFt + 300
		eq(t, poll(c), "airborne Colt one one 2 false")
		taxiTo(c, "COLT 1-1", "F-15C", air, 0.5, 0) // back, taxiing in
		eq(t, poll(c))
	})
	t.Run("heading and angels from the mission", func(t *testing.T) {
		for _, x := range []struct{ fwd, right float64 }{{10, 0}, {0, 10}, {-10, 0}, {0, -10}} {
			c := setup(t)
			taxiTo(c, "COLT 1-1", "F-15C", air, 0.5, 0)
			poll(c)
			lon, lat := offsetNm(x.fwd, x.right)
			c.SetAIRoutes(map[string]AIRoute{"COLT 1-1": {To: orb.Point{lon, lat}, AltFt: 8200}})
			taxiTo(c, "COLT 1-1", "F-15C", air, 0, -1.5)
			c.allPositions["COLT 1-1"].AltFt = testFieldElevFt + 500
			ct := c.allPositions["COLT 1-1"]
			want := c.ToMagnetic(bearingDegFromTo(orb.Point{ct.Lon, ct.Lat}, orb.Point{lon, lat}))
			got := c.PollAICalls(time.Now())
			if len(got) != 1 || got[0].Kind != AIAirborne || got[0].Angels != 8 || got[0].Heading < 10 || got[0].Heading > 360 || got[0].Heading%10 != 0 {
				t.Fatalf("got %+v", got)
			}
			if d := math.Abs(math.Mod(float64(got[0].Heading)-want+540, 360) - 180); d > 5.01 {
				t.Errorf("heading %d, want near %.0f", got[0].Heading, want)
			}
		}
	})
	t.Run("mission restarted without removing its objects", func(t *testing.T) {
		c := setup(t)
		taxiTo(c, "COLT 1-1", "F-15C", air, 0.5, 0)
		eq(t, poll(c), "taxi Colt one one 1 false")
		c.NewMission()
		eq(t, poll(c))
		taxiTo(c, "Raider 11", "FA-18C_hornet", air, 0.6, 0)
		taxiTo(c, "COLT 1-1", "F-15C", air, 0.5, 0)
		eq(t, poll(c), "taxi Colt one one 1 false")
		taxiTo(c, "COLT 1-1", "F-15C", air, 0.1, 0)
		eq(t, poll(c), "ready Colt one one 1 false")
	})
	t.Run("startup, one at a time, smallest first", func(t *testing.T) {
		c := setup(t)
		lon, lat := offsetNm(0.5, 0)
		for _, cs := range []string{"COLT 1-1", "COLT 1-2", "SHELL 1-1"} {
			c.UpdateAnyPosition(cs, "F-15C", air, lon, lat, testFieldElevFt, 0, 0, 0)
		}
		at := time.Now()
		pollAt := func(d time.Duration) (out []string) {
			c.lastFeedAt = at.Add(d)
			for _, a := range c.PollAICalls(at.Add(d)) {
				out = append(out, string(a.Kind)+" "+a.Callsign)
			}
			return out
		}
		eq(t, pollAt(0)) // the player has only just arrived
		eq(t, pollAt(31*time.Second), "startup SHELL 1-1")
		eq(t, pollAt(40*time.Second))
		eq(t, pollAt(57*time.Second), "startup COLT 1-1")
		eq(t, pollAt(90*time.Second))
		if !c.AIStillParked("COLT 1-1") {
			t.Error("parked jet not parked")
		}
	})
	t.Run("angels, wingman on the runway, handoff at seven miles", func(t *testing.T) {
		c := setup(t)
		for _, cs := range []string{"COLT 1-1", "COLT 1-2", "VENOM 1-1"} {
			taxiTo(c, cs, "F-15C", air, 0.5, 0)
		}
		poll(c)
		fly := func(cs string, nm, agl float64) {
			lon, lat := offsetNm(0, -nm)
			c.UpdateAnyPosition(cs, "F-15C", air, lon, lat, testFieldElevFt+agl, 0, 0, 0)
		}
		taxiTo(c, "COLT 1-2", "F-15C", air, 0, -0.5) // rolling
		fly("COLT 1-1", 1.2, 400)
		a := c.PollAICalls(time.Now())
		if len(a) != 1 || a[0].Kind != AIAirborne || a[0].Clear || a[0].Angels != 3 { // the active is not clear yet
			t.Fatalf("airborne: %+v", a)
		}
		eq(t, poll(c))
		fly("COLT 1-2", 1.2, 400)
		eq(t, poll(c), "clear Colt one two 2 false")
		eq(t, poll(c))
		fly("VENOM 1-1", 1.2, 400)
		if a = c.PollAICalls(time.Now()); len(a) != 1 || a[0].Angels != 4 {
			t.Fatalf("next departure: %+v", a)
		}
		fly("COLT 1-1", 6.5, 5000)
		eq(t, poll(c))
		dist := float64(c.airfieldState.Airfield.DepartureDistNm)
		if dist == 0 {
			dist = defaultDepartureDistNm
		}
		fly("COLT 1-1", dist+1, 5000)
		if a = c.PollAICalls(time.Now()); len(a) != 1 || a[0].Kind != AIHandoff || a[0].Angels < 5 || a[0].DistNm != int(dist) {
			t.Fatalf("handoff: %+v", a)
		}
		eq(t, poll(c))
	})
	t.Run("flight of four: one airborne call, the last jet calls clear", func(t *testing.T) {
		c := setup(t)
		jets := []string{"DODGE 1-1", "DODGE 1-2", "DODGE 1-3", "DODGE 1-4"}
		for _, cs := range jets {
			taxiTo(c, cs, "A6E", air, 0.5, 0)
		}
		poll(c)
		for i, want := range []string{"airborne Dodge one one 4 false", "", "", "clear Dodge one four 4 false"} {
			lon, lat := offsetNm(0, -2)
			c.UpdateAnyPosition(jets[i], "A6E", air, lon, lat, testFieldElevFt+400, 0, 0, 0)
			if want == "" {
				eq(t, poll(c))
			} else {
				eq(t, poll(c), want)
			}
		}
		eq(t, poll(c))
	})
	t.Run("wingman still at the hold: not clear", func(t *testing.T) {
		c := setup(t)
		taxiTo(c, "HAMMER 3-1", "A6E", air, 0.5, 0)
		taxiTo(c, "HAMMER 3-2", "A6E", air, 0.12, 0)
		// DCS calls it A6E; the tower says A-6.
		if a := c.PollAICalls(time.Now()); len(a) != 1 || a[0].Type != "A-6" {
			t.Fatalf("taxi: %+v", a)
		}
		lon, lat := offsetNm(0, -1.5)
		c.UpdateAnyPosition("HAMMER 3-1", "A6E", air, lon, lat, testFieldElevFt+400, 0, 0, 0)
		if a := c.PollAICalls(time.Now()); len(a) != 1 || a[0].Kind != AIAirborne || a[0].Clear {
			t.Fatalf("airborne: %+v", a)
		}
	})
	t.Run("behind other traffic", func(t *testing.T) {
		c := setup(t)
		taxiTo(c, "HAWG 1-1", "A-10A", air, 0, -0.8)
		taxiTo(c, "COLT 1-1", "F-15C", air, 0.1, 0)
		eq(t, poll(c), "ready Colt one one 1 true")
	})
	t.Run("parked jet and players say nothing", func(t *testing.T) {
		c := setup(t)
		lon, lat := offsetNm(0.5, 0)
		c.UpdateAnyPosition("COLT 1-1", "F-15C", air, lon, lat, testFieldElevFt, 0, 0, 0)
		eq(t, poll(c))
	})
	t.Run("inbound AI that lands says nothing", func(t *testing.T) {
		c := setup(t)
		lon, lat := offsetNm(0.5, 0)
		c.UpdateAnyPosition("COLT 1-1", "F-15C", air, lon, lat, testFieldElevFt+1500, 0, 0, 0)
		eq(t, poll(c))
		taxiTo(c, "COLT 1-1", "F-15C", air, 0.4, 0)
		eq(t, poll(c))
	})
	t.Run("not cleared while a player is lined up", func(t *testing.T) {
		c := setup(t)
		p := c.airfieldState.GetOrCreate("Raider 11")
		p.HoldingShort, p.AutoReleaseAt = true, time.Now().Add(time.Minute)
		c.airfieldState.EnqueueDeparture(p)
		taxiTo(c, "COLT 1-1", "F-15C", air, 0.1, 0)
		eq(t, poll(c))
		if c.AIReadyStillOK("COLT 1-1") {
			t.Fatal("AI takeoff clearance allowed over a lined-up player")
		}
		p.AutoReleaseAt = time.Time{}
		eq(t, poll(c), "ready Colt one one 1 false")
	})
}
