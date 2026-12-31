package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/vsfg7/atc/pkg/story"
)

func TestStoryVoicesExist(t *testing.T) {
	all, _ := story.Dir("../../stories")
	for _, s := range all {
		for who, v := range s.Voices {
			if storyVoices[v] == "" {
				t.Errorf("%s: %s has voice %q, which does not exist", s.ID, who, v)
			}
		}
		for _, l := range s.Lines {
			for _, y := range l.Says {
				if isChatterCall(y.Speaker) {
					t.Errorf("%s: %q is one of Command's made-up flights", s.ID, y.Speaker)
				}
			}
		}
	}
}

func TestStoryMissionFits(t *testing.T) {
	dir := t.TempDir()
	s := &story.Story{Mission: "IRON_HAND", Not: "GER05"}
	if !storyMissionFits(s, dir) {
		t.Error("no hook file: want allowed")
	}
	for name, want := range map[string]bool{`C:\Missions\vSFG7_GCW_01_IRON_HAND_v1.18.miz`: true, `C:\Missions\vSFG7_GCW_02_X.miz`: false,
		`C:\Missions\S1_01_IRON_HAND.miz`: true, `C:\Missions\vSFG7_GER05_01_IRON_HAND_v1.1.miz`: false} {
		os.WriteFile(filepath.Join(dir, "current_mission.txt"), []byte(name), 0644)
		if got := storyMissionFits(s, dir); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

// Our own transmissions do not count as a pilot breaking in; a pilot does.
func TestCommandNetPilotSince(t *testing.T) {
	freshChatter(t)
	old, oldF := flagCommandName, flagCommandFreq
	flagCommandName, flagCommandFreq = "Keystone", "282.0"
	defer func() { flagCommandName, flagCommandFreq = old, oldF }()
	n := &chatterNet{players: map[string]bool{}}
	start := time.Now().Add(-time.Millisecond)
	towerChatter.setOnAir("Dodge 1-1", true)
	n.noteAudio("DODGE-1-1")
	n.noteAudio("") // joined a moment ago
	if !n.lastHeard().IsZero() {
		t.Error("our own story pilot counted as traffic")
	}
	towerChatter.setOnAir("Dodge 1-1", false)
	n.noteAudio("Keystone")
	if n.pilotSince(start) {
		t.Error("Keystone's own call counted as a pilot")
	}
	n.noteAudio("Raider 302 | Jedi")
	if !n.pilotSince(start) {
		t.Error("a real pilot was missed")
	}
}

func TestKeystoneIsAddressed(t *testing.T) {
	for _, call := range []string{"Keystone, Raider 302, radio check", "Command, Raider 302, radio check", "Key stone, Raider 302, radio check"} {
		cs := joinCallsignDigits(extractCallsignSkippingAddress(call, commandAddresses...))
		if cs != "Raider 302" {
			t.Errorf("%q: callsign %q", call, cs)
		}
	}
	for _, af := range append(airfield.FieldsForMap("germany"), append(airfield.FieldsForMap("kola"), airfield.KolaFoothold...)...) {
		if af.HandoffCallsign != "Keystone" || !af.HandsOffToCommand() {
			t.Errorf("%s hands off to %q", af.ICAO, af.HandoffCallsign)
		}
	}
}

func TestGermanyATISIsAtWar(t *testing.T) {
	for _, st := range atisStationsForMap("germany") {
		if strings.Contains(strings.ToLower(st.Advisory), "training") {
			t.Errorf("%s still says %q", st.ICAO, st.Advisory)
		}
	}
	if !strings.Contains(atisStationsForMap("caucasus")[0].Advisory, "training") {
		t.Error("the other theatres' advisory changed")
	}
}

func TestKolaATISAtWarOnlyInTheStoryMission(t *testing.T) {
	dir := t.TempDir()
	b, err := os.ReadFile("../../stories/kola05_01_iron_hand.txt")
	if err != nil {
		t.Fatal(err)
	}
	os.Mkdir(filepath.Join(dir, "stories"), 0755)
	os.WriteFile(filepath.Join(dir, "stories", "kola05_01_iron_hand.txt"), b, 0644)
	const usual = "vSFG-7 training flights in area."
	for miz, war := range map[string]bool{"": false, `C:\M\vSFG7_KOLA05_01_IRON_HAND_v1.0.miz`: true,
		`C:\M\Foothold_Ko_6.6.0_vSFG7_v1.92.miz`: false, `C:\M\vSFG-7_Training_Mission_KO V1.64.miz`: false,
		`C:\M\vSFG7_GER05_01_IRON_HAND_v1.2.miz`: false} {
		os.WriteFile(filepath.Join(dir, "current_mission.txt"), []byte(miz), 0644)
		if got := atisAdvisory(usual, "kola", dir); (got == atisWarAdvisory) != war {
			t.Errorf("%q: %q", miz, got)
		}
	}
	s := loadStoryIn(filepath.Join(dir, "stories"), "", "kola", "ENBO")
	if s == nil || airfield.TheatreOfICAO("ENBO") != "kola" {
		t.Error("Bodo Tower does not find its story")
	}
}
