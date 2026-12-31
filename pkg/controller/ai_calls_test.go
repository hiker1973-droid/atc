package controller

import (
	"bufio"
	"fmt"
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
		ramsteinReplay(t, c, func(at int) {
			for _, a := range c.PollAICalls(time.Now()) {
				t.Logf("%d s: %+v", at, a)
				got = append(got, string(a.Kind)+" "+a.Callsign)
			}
		})
		want := []string{"taxi HAWG 2-1", "taxi HAWG 3-1", "ready HAWG 3-1", "airborne HAWG 3-1", "ready HAWG 2-1", "airborne HAWG 2-1"}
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
