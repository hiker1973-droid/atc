package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/vsfg7/atc/pkg/controller"
	"github.com/vsfg7/atc/pkg/miz"
)

func freshChatter(t *testing.T) {
	t.Helper()
	old := towerChatter
	towerChatter = &towerChatterState{names: map[string]bool{}, freq: 133.21}
	t.Cleanup(func() { towerChatter = old })
}

var testWx = aiWeather{wind: "two four zero at six", altimeter: "three zero zero eight", handoff: "Keystone, two eight two point zero"}

func TestAIStartupAndHandoffLines(t *testing.T) {
	c := controller.AICall{Kind: controller.AIStartup, Callsign: "SHELL 1-1", Spoken: "Shell one one", Size: 1, Type: "KC-135", DistNm: 7, Angels: 6}
	first, answer := aiCallLines(c, "Bodo Tower", testWx)
	if first != "Bodo Ground, Shell one one, single KC-135, request startup." || !strings.HasPrefix(answer, "Shell one one, Bodo Ground, startup approved") {
		t.Errorf("startup: %q / %q", first, answer)
	}
	c.Kind = controller.AIHandoff
	first, answer = aiCallLines(c, "Bodo Tower", testWx)
	if first != "" || answer != "Shell one one, Bodo Departure, seven miles, angels six, leaving my airspace, contact Keystone, two eight two point zero. Good day." {
		t.Errorf("handoff: %q / %q", first, answer)
	}
}

// AI pilots now say what players say. Straight after an AI call the same call
// from a real pilot must get through; the AI's own line heard back must not.
func TestPlayerNotTakenForAIPilot(t *testing.T) {
	freshChatter(t)
	for _, k := range []controller.AICallKind{controller.AIStartup, controller.AITaxi, controller.AIReady, controller.AIAirborne, controller.AIClear, controller.AIHandoff} {
		for _, cs := range []string{"DODGE 1-1", "COLT 1-1", "HAWG 3-1", "SHELL 1-1"} {
			resetOwnTX()
			c := controller.AICall{Kind: k, Callsign: cs, Spoken: cs[:len(cs)-4] + " one one", Size: 2, Type: "F-15", Runway: "27", Clear: true, Heading: 60, Angels: 4, DistNm: 7}
			x := &aiExchange{call: c}
			x.first, x.answer = aiCallLines(c, "Ramstein Tower", testWx)
			playAIExchange(x, func([]byte, string) {}, "ETAR-ATC", func(string) {})
			for _, heard := range []string{
				"Ramstein Ground, Raider 302, request startup.",
				"Ramstein Ground, Raider 302, flight of two F-18s, request startup.",
				"Ramstein Tower, Raider 302, request taxi.",
				"Ramstein Tower, Raider 302, flight of two F-18s, ready to taxi.",
				"Ramstein Tower, Raider 302, holding short runway 27.",
				"Ramstein Tower, Raider 302, airborne, clear active 27.",
				"Ramstein Tower, Raider 302, airborne, clear active two seven.",
				"Raider 302, airborne, clear active 27.",
				"Ramstein Tower, Raider 302, turn heading 060, climbing angels four, seven miles.",
				"Ramstein Tower, Raider 302, climbing angels four, expect handoff at seven DME.",
			} {
				if towerChatter.isEcho(heard) {
					t.Errorf("after %s %s the pilot's %q is ignored", cs, k, heard)
				}
			}
			if len(echoMessage(x.answer)) >= ownEchoMinWords && !towerChatter.isEcho(x.answer) {
				t.Errorf("own answer %q not recognised", x.answer)
			}
			if x.first != "" && len(echoMessage(x.first)) >= ownEchoMinWords && !towerChatter.isEcho(x.first) {
				t.Errorf("own line %q not recognised", x.first)
			}
		}
	}
}

func TestAIDepartureHeading(t *testing.T) {
	for _, x := range []struct {
		size, heading int
		rwy, want     string
	}{
		{2, 60, "27", "Colt one one flight, Ramstein Tower, turn heading zero six zero, "},
		{1, 360, "27", "Colt one one, Ramstein Tower, turn heading three six zero, "},
		{2, 280, "27", "Colt one one flight, Ramstein Tower, fly runway heading, "},
		{2, 360, "01L", "Colt one one flight, Ramstein Tower, fly runway heading, "},
		{2, 0, "27", "Colt one one flight, Ramstein Tower, "},
	} {
		c := controller.AICall{Kind: controller.AIAirborne, Callsign: "COLT 1-1", Spoken: "Colt one one", Size: x.size, Runway: x.rwy, Clear: true, Heading: x.heading, Angels: 8, DistNm: 7}
		_, got := aiCallLines(c, "Ramstein Tower", testWx)
		rest, ok := strings.CutPrefix(got, x.want)
		if !ok || (rest != "climb to angels eight, expect handoff at seven miles." && rest != "proceed to angels eight, expect handoff at seven miles.") {
			t.Errorf("%+v: %q", x, got)
		}
	}
}

// The real missions, where they are on this PC: every flight gets a heading.
func TestDepartureHeadingsInMissions(t *testing.T) {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, "Saved Games", "DCS", "Missions")
	old := flagTowerChatter
	flagTowerChatter = true
	defer func() { flagTowerChatter = old }()
	for _, f := range []struct {
		miz string
		af  *airfield.Airfield
		lat float64
		lon float64
	}{
		{"Germany/Missions/Cold War VFR Pack/vSFG7_GER05_01_IRON_HAND_v1.7_DAY.miz", airfield.ETAR, 49.4369, 7.57},
		{"KOLA/Iron Hand 2005 Kola/vSFG7_KOLA05_01_IRON_HAND_v1.8_DAY.miz", airfield.ENBO, 67.2692, 14.3653},
	} {
		d, err := miz.ReadDepartures(filepath.Join(dir, f.miz))
		if os.IsNotExist(err) {
			t.Skip("mission not here")
		}
		if err != nil {
			t.Fatal(err)
		}
		cap := []string{"COLT 1-1"}
		if f.af == airfield.ENBO {
			cap = []string{"RAIDER 3-1", "RAIDER 4-1"}
		}
		for _, u := range append(cap, "SHELL 1-1", "VENOM 1-1", "DODGE 1-1", "HAWG 3-1", "DODGE 2-1", "HAMMER 1-1", "HAMMER 2-1", "HAMMER 3-1", miz.GroupKey("RAIDER 1")) {
			if _, ok := d[u]; !ok {
				t.Errorf("%s: no first leg", u)
				continue
			}
			c := controller.NewATCController("Tower", f.af)
			b := math.Atan2((d[u].To[0]-f.lon)*math.Cos(f.lat*math.Pi/180), d[u].To[1]-f.lat) * 180 / math.Pi
			t.Logf("%s %s: magnetic %.0f, angels %.0f", f.af.ICAO, u, c.ToMagnetic(math.Mod(b+360, 360)), d[u].AltFt/1000)
		}
		for _, u := range []string{"ROUGH RIDER 1-1", "ROUGH RIDER 2-1"} {
			if _, ok := d[u]; ok {
				t.Errorf("%s is a helicopter and got a heading", u)
			}
		}
	}
}

func TestAIClearCall(t *testing.T) {
	first, answer := aiCallLines(controller.AICall{Kind: controller.AIClear, Callsign: "DODGE 1-4", Spoken: "Dodge one four", Size: 4, Runway: "25"}, "Bodo Tower", testWx)
	if first != "Bodo Tower, Dodge one four, airborne, clear active two five." || answer != "Dodge one four, Bodo Tower, roger." {
		t.Errorf("%q / %q", first, answer)
	}
	if towerChatterVoice("DODGE 1-4").eleven.ID == towerChatterVoice("DODGE 1-1").eleven.ID {
		t.Error("the wingman has his lead's voice")
	}
}

func TestAICallLines(t *testing.T) {
	for _, cs := range []string{"HAWG 2-1", "COLT 1-1", "PHANTOM 3-1", "UZI 4-1"} {
		for _, k := range []controller.AICallKind{controller.AITaxi, controller.AIReady, controller.AIAirborne} {
			for _, follow := range []bool{false, true} {
				c := controller.AICall{Kind: k, Callsign: cs, Spoken: "Hawg two one", Size: 4, Type: "A-10", Runway: "27", Follow: follow, Clear: true, Angels: 5, DistNm: 7}
				first, answer := aiCallLines(c, "Ramstein Tower", testWx)
				if k == controller.AIReady && !strings.Contains(answer, "wind two four zero at six") {
					t.Errorf("takeoff clearance without the wind: %q", answer)
				}
				if k == controller.AIAirborne && (first != "Ramstein Tower, Hawg two one, airborne, clear active two seven." ||
					!strings.HasSuffix(answer, "angels five, expect handoff at seven miles.")) {
					t.Errorf("airborne: %q / %q", first, answer)
				}
				if !strings.HasPrefix(first, "Ramstein Tower, Hawg two one") || !strings.HasPrefix(strings.Replace(answer, "one flight,", "one,", 1), "Hawg two one, Ramstein Tower, ") {
					t.Errorf("%s %s: %q / %q", cs, k, first, answer)
				}
				if k == controller.AITaxi && !strings.Contains(first, "flight of four A-10s") {
					t.Errorf("taxi call without the flight: %q", first)
				}
				if got := strings.Contains(answer, "cleared for "); got != (k == controller.AIReady) {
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

// The pilot is heard while the tower answers an AI flight; nothing of ours is.
func TestPilotHeardOverTowersOwnAnswer(t *testing.T) {
	freshChatter(t)
	towerChatter.setOnAir("COLT 1-1", true)
	towerChatter.setOnAir("COLT 1-1", false)
	for name, want := range map[string]bool{"Raider 302 | Jedi": true, "ETAR-ATC": false, "COLT-1-1": false, "COLT 1-1": false, "": false} {
		if got := towerChatter.realPilot(name); got != want {
			t.Errorf("%q: real pilot %v, want %v", name, got, want)
		}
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
	// The heading goes first: the jet is flying away, the taxi call can wait.
	if next == nil || next.Callsign != "COLT 1-1" || len(rest) != 1 || rest[0].Callsign != "HAWG 2-1" {
		t.Fatalf("got %+v, rest %+v", next, rest)
	}
	// Two just airborne: the one running out of time first.
	if next, _ := nextAICall([]controller.AICall{mk(controller.AIAirborne, "COLT 1-1", 5*time.Second),
		mk(controller.AIAirborne, "HAWG 2-1", 40*time.Second)}, now, ctrl); next == nil || next.Callsign != "HAWG 2-1" {
		t.Fatalf("got %+v", next)
	}
	// Tacview has no such jet: a takeoff call is never made for it.
	if next, _ := nextAICall([]controller.AICall{mk(controller.AIReady, "HAWG 2-1", 0)}, now, ctrl); next != nil {
		t.Fatalf("ready call for a jet that is gone: %+v", next)
	}
}

// Both cautions are said; the wake one used to replace the traffic one.
func TestAIWakeAndTraffic(t *testing.T) {
	for _, cs := range []string{"HAWG 3-1", "COLT 1-1"} {
		c := controller.AICall{Kind: controller.AIReady, Callsign: cs, Spoken: "Hawg three one", Size: 2, Runway: "25", Follow: true,
			Wake: "caution wake turbulence, heavy KC-135 ahead"}
		_, answer := aiCallLines(c, "Bodo Tower", testWx)
		if !strings.Contains(answer, "Bodo Tower, caution wake turbulence, heavy KC-135 ahead, follow the departing traffic, ") {
			t.Errorf("%q", answer)
		}
		c.Follow = false
		if _, answer = aiCallLines(c, "Bodo Tower", testWx); strings.Contains(answer, "follow") || !strings.Contains(answer, "ahead, ") {
			t.Errorf("%q", answer)
		}
	}
}
