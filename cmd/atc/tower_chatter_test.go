package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/vsfg7/atc/pkg/controller"
)

func freshChatter(t *testing.T) {
	t.Helper()
	old := towerChatter
	towerChatter = &towerChatterState{names: map[string]bool{}, freq: 133.21}
	t.Cleanup(func() { towerChatter = old })
}

func TestAICallLines(t *testing.T) {
	for _, cs := range []string{"HAWG 2-1", "COLT 1-1", "PHANTOM 3-1", "UZI 4-1"} {
		for _, k := range []controller.AICallKind{controller.AITaxi, controller.AIReady, controller.AIAirborne} {
			for _, follow := range []bool{false, true} {
				c := controller.AICall{Kind: k, Callsign: cs, Spoken: "Hawg two one", Size: 4, Type: "A-10", Runway: "27", Follow: follow}
				first, answer := aiCallLines(c, "Ramstein Tower")
				if !strings.HasPrefix(first, "Ramstein Tower, Hawg two one") || !strings.HasPrefix(answer, "Hawg two one, Ramstein Tower, ") {
					t.Errorf("%s %s: %q / %q", cs, k, first, answer)
				}
				if k == controller.AITaxi && !strings.Contains(first, "flight of four A-10s") {
					t.Errorf("taxi call without the flight: %q", first)
				}
				if got := strings.Contains(answer, "cleared for takeoff"); got != (k == controller.AIReady) {
					t.Errorf("%s: takeoff clearance %v in %q", k, got, answer)
				}
			}
		}
	}
}

func TestTowerChatterYieldsToPilots(t *testing.T) {
	freshChatter(t)
	dir := t.TempDir()
	now := time.Now()
	if !towerChatter.allowed(dir, now) {
		t.Fatal("quiet net: want allowed")
	}
	if towerChatter.dropAudio("Raider 302 | Jedi") {
		t.Fatal("a real pilot was dropped")
	}
	if towerChatter.allowed(dir, time.Now()) {
		t.Fatal("allowed straight after a pilot spoke")
	}
	if !towerChatter.allowed(dir, time.Now().Add(towerChatterQuiet)) {
		t.Fatal("want allowed once the net is quiet again")
	}
	old := flagAirfield
	flagAirfield = "ETAR"
	defer func() { flagAirfield = old }()
	before := towerChatter.heard
	if towerChatter.dropAudio("ETAR-ATC") || towerChatter.heard != before {
		t.Fatal("the tower's own reply counted as a pilot")
	}
	os.WriteFile(filepath.Join(dir, towerChatterOffFile), nil, 0644)
	if towerChatter.allowed(dir, time.Now().Add(time.Hour)) {
		t.Fatal("tower_chatter.off ignored")
	}
}

func TestTowerNeverHearsItsAIPilots(t *testing.T) {
	freshChatter(t)
	if towerChatter.dropAudio("HAWG-2-1") {
		t.Fatal("a name we never used was dropped")
	}
	towerChatter.setOnAir("HAWG 2-1", true)
	for _, n := range []string{"HAWG-2-1", "HAWG 2-1", ""} { // "" = joined a moment ago
		if !towerChatter.dropAudio(n) {
			t.Errorf("%q not dropped", n)
		}
	}
	towerChatter.setOnAir("HAWG 2-1", false)
	if !towerChatter.dropAudio("HAWG-2-1") || towerChatter.dropAudio("") {
		t.Error("after the call: want the AI name dropped and an unnamed client heard")
	}
}

func TestPlayAIExchange(t *testing.T) {
	for _, breakIn := range []bool{false, true} {
		freshChatter(t)
		x := &aiExchange{call: controller.AICall{Callsign: "HAWG 2-1"}, first: "Ramstein Tower, Hawg two one is airborne.", answer: "Hawg two one, Ramstein Tower, copy airborne."}
		var sent []string
		muted := 0
		playAIExchange(x, func(_ []byte, name string) {
			sent = append(sent, name)
			if muted > 0 && len(sent) == 1 {
				t.Error("receiver muted while the AI pilot speaks")
			}
			if breakIn {
				time.Sleep(2 * time.Millisecond)
				towerChatter.dropAudio("Raider 302 | Jedi")
			}
		}, "ETAR-ATC", func(string) { muted++ })
		want := "HAWG 2-1,ETAR-ATC"
		if breakIn {
			want = "HAWG 2-1"
		}
		if got := strings.Join(sent, ","); got != want {
			t.Errorf("break-in %v: sent %s, want %s", breakIn, got, want)
		}
		if !towerChatter.isEcho("Ramstein Tower, Hawg two one is airborne") {
			t.Error("our own line heard back is not recognised")
		}
	}
}

func TestNextAICall(t *testing.T) {
	now := time.Now()
	ctrl := controller.NewATCController("Ramstein Tower", airfield.ETAR)
	mk := func(k controller.AICallKind, cs string, age time.Duration) controller.AICall {
		return controller.AICall{Kind: k, Callsign: cs, At: now.Add(-age)}
	}
	next, rest := nextAICall([]controller.AICall{
		mk(controller.AITaxi, "HAWG 1-1", time.Minute), // too late to say
		mk(controller.AITaxi, "HAWG 2-1", 10*time.Second),
		mk(controller.AIAirborne, "COLT 1-1", 5*time.Second),
	}, now, ctrl)
	if next == nil || next.Callsign != "HAWG 2-1" || len(rest) != 1 || rest[0].Callsign != "COLT 1-1" {
		t.Fatalf("got %+v, rest %+v", next, rest)
	}
	// Tacview has no such jet: a takeoff call is never made for it.
	if next, _ := nextAICall([]controller.AICall{mk(controller.AIReady, "HAWG 2-1", 0)}, now, ctrl); next != nil {
		t.Fatalf("ready call for a jet that is gone: %+v", next)
	}
}
