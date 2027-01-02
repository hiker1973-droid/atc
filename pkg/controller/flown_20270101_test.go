package controller

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
)

// The two flights of 2027-01-01 (Raider 302 and 303), replayed from Tacview.

type flown struct {
	c    *ATCController
	sent []string
	ai   []string
}

func replayFlight(t *testing.T, file, tower string, af *airfield.Airfield, rwy string, say map[int][2]string) *flown {
	t.Helper()
	c := NewATCController(tower, af)
	r := &flown{c: c}
	c.airfieldState.ActiveRunway = rwy
	c.departureLine = true
	at := 0
	c.SetTransmitFn(func(_ context.Context, text string) { r.sent = append(r.sent, fmt.Sprintf("%d %s", at, text)) })
	c.MarkPlayer("Raider 302")
	c.MarkPlayer("Raider 303")
	f, err := os.Open("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	step := func() {
		for s := at - 2; s <= at; s++ {
			if x, ok := say[s]; ok {
				req := ParseIntent(x[1], tower)
				req.Origin = x[0]
				c.HandleRequest(context.Background(), req)
			}
		}
		for _, a := range c.PollAICalls(time.Now()) {
			r.ai = append(r.ai, fmt.Sprintf("%s %s", a.Kind, a.Callsign))
			t.Logf("%d s: %s %s follow=%v wake=%q linedUp=%v", at, a.Kind, a.Callsign, a.Follow, a.Wake, a.LinedUp)
			if a.Kind == AIReady && a.Wake != "" {
				r.ai[len(r.ai)-1] += " wake"
			}
		}
		c.checkConflicts(context.Background())
	}
	for sc := bufio.NewScanner(f); sc.Scan(); {
		p := strings.Split(sc.Text(), ",")
		if len(p) != 6 || strings.HasPrefix(p[0], "#") {
			continue
		}
		var s int
		var lon, lat, alt float64
		fmt.Sscan(p[0], &s)
		fmt.Sscan(p[3], &lon)
		fmt.Sscan(p[4], &lat)
		fmt.Sscan(p[5], &alt)
		for at != 0 && at < s { // steps with nobody moving count too
			step()
			at += 3
		}
		at = s
		c.UpdateAnyPosition(p[1], p[2], "Air+FixedWing", lon, lat, alt, 0, 0, 0)
	}
	step()
	for _, s := range r.sent {
		t.Log(s)
	}
	return r
}

func (r *flown) ready() (out []string) {
	for _, a := range r.ai {
		if x, ok := strings.CutPrefix(a, "ready "); ok {
			out = append(out, x)
		}
	}
	return out
}

func TestRamsteinFlown20270101(t *testing.T) {
	r := replayFlight(t, "ramstein_20270101.csv", "Ramstein Tower", airfield.ETAR, "27", map[int][2]string{
		339: {"b", "Tower, Raider 303, request taxi."},
		406: {"a", "Ramstein Ground, Raider 302, request taxi."},
		619: {"a", "Ramstein Tower, Raider 302 holding short runway 27."},
		778: {"b", "Ramstein Tower, Raider 303, holding short runway 27."},
	})
	// Cleared in the order they took off; Venom right behind the rolling tanker.
	want := []string{"SHELL 1-1", "VENOM 1-1 wake", "DODGE 1-1", "HAWG 3-1"}
	if got := r.ready(); len(got) < 4 || !strings.HasPrefix(strings.Join(got, "|"), "SHELL 1-1|VENOM 1-1 wake|DODGE 1-1") {
		t.Errorf("AI clearances: want %q first, got %q", want, got)
	}
	for _, s := range r.sent {
		if strings.Contains(s, "cleared for") || strings.Contains(s, "clear for") || strings.Contains(s, "line up") {
			if !strings.Contains(s, "Raider 302") {
				t.Errorf("first player cleared: %q, want Raider 302, first at the hold", s)
			}
			return
		}
	}
	t.Error("no player was cleared")
}

func TestBodoFlown20270101(t *testing.T) {
	r := replayFlight(t, "bodo_20270101.csv", "Bodo Tower", airfield.ENBO, "25", map[int][2]string{
		524: {"a", "Bodo Tower, Raider 302, request taxi."},
		537: {"b", "Bodo Tower, Raider 303, request taxi."},
		745: {"a", "Bodo Tower, flight of two F-18s, 302 and 305, holding short runway 25."},
	})
	want := []string{"HAMMER 1-1", "HAMMER 3-1", "DODGE 1-1", "HAMMER 2-1", "DODGE 2-1"}
	if got := r.ready(); len(got) < 5 || !reflect.DeepEqual(got[:5], want) {
		t.Errorf("AI clearances: want %q, got %q", want, got)
	}
	ok := false
	for _, s := range r.sent {
		ok = ok || strings.Contains(s, "Raider 302") && strings.Contains(s, "Hawg three one")
		if strings.Contains(s, "no callsign") {
			t.Errorf("sent %q", s)
		}
	}
	if !ok {
		t.Error("the flight's holding short call got no answer as Raider 302")
	}
}
