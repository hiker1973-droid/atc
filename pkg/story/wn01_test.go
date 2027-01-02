package story

import (
	"fmt"
	"strings"
	"testing"
)

func coldOpen(t *testing.T, station string) *world {
	t.Helper()
	s, err := Load("../../stories/kola_wn01_cold_open.txt")
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, e: NewEngine(s, station), ids: map[string]string{}}
	w.e.Feed.Connected()
	w.e.Feed.Line("#0")
	w.e.Control(true, 1)
	w.add("Midas 1-1", "Midas 1", jet, 69, 33, 26000)
	w.add("NORSE 1-1", "NORSE 1", jet, 67.2692, 14.3653, 42)
	w.run(600) // the server sits empty
	w.want("")
	return w
}

// raid puts a group in the air.
func (w *world) raid(group string, n int) {
	for i := 1; i <= n; i++ {
		w.add(fmt.Sprintf("%s-%d", group, i), group, jet, 69.5, 29, 30000)
	}
}

func TestColdOpen(t *testing.T) {
	w := coldOpen(t, "command")
	w.add("RAIDER 302 | Jedi", "Raider 2", jet, 67.9, 13.4, 72) // on Mother's deck
	w.ids["R"] = w.ids["RAIDER 302 | Jedi"]
	w.run(100)
	w.want("1")
	w.at("NORSE 1-1", 67.25, 14.0, 3000)
	w.run(185)
	w.want("3")
	w.at("R", 67.9, 13.3, 73) // taxiing on deck is not flying
	w.run(200)
	w.want("")
	w.at("R", 67.95, 13.3, 900)
	w.run(125)
	w.want("5")
	w.run(26*60 - 100 - 185 - 200 - 125 - 2)
	w.want("")
	w.run(4)
	w.want("6") // 26 minutes after the pilot, not after the server start
	w.run(236)
	w.raid("Backfire 1", 3)
	w.raid("Backfire 3", 3)
	w.raid("Jammer 1", 1)
	w.raid("Jammer 2", 1)
	w.run(14)
	w.want("7")
	w.run(138)
	w.want("")
	w.run(5)
	w.want("8")
	w.raid("Backfire 2", 4)
	w.run(200)
	w.raid("Backfire 4", 3)
	w.run(60)
	w.want("") // nothing gives the rest of the raid away
	w.kill("Jammer 1-1")
	w.run(10)
	w.want("9")
	for i := 1; i <= 3; i++ {
		w.kill(fmt.Sprintf("Backfire 1-%d", i))
		w.kill(fmt.Sprintf("Backfire 3-%d", i))
		w.run(10)
	}
	w.want("12") // two died together, so "first bomber" was no longer true
	for i := 1; i <= 4; i++ {
		w.kill(fmt.Sprintf("Backfire 2-%d", i))
	}
	w.run(30)
	w.want("")
	for i := 1; i <= 3; i++ {
		w.kill(fmt.Sprintf("Backfire 4-%d", i))
	}
	w.run(10)
	w.want("13")
}

func TestColdOpenEarlyPushAndVenomHome(t *testing.T) {
	w := coldOpen(t, "command")
	w.add("VENOM 201 | X", "Venom 1", jet, 67.2692, 14.3653, 42)
	w.run(100)
	w.want("1")
	w.raid("Backfire 1", 3) // pushed from F10
	w.raid("Jammer 1", 1)
	w.run(20)
	w.want("7")
	w.kill("Jammer 1-1")
	w.run(1600) // no jamming, no warning of a raid that is already here
	w.want("")

	w = coldOpen(t, "tower")
	w.add("VENOM 201 | X", "Venom 1", jet, 67.2692, 14.3653, 42)
	w.ids["V"] = w.ids["VENOM 201 | X"]
	w.run(250)
	w.want("2")
	w.at("V", 68.4, 16.0, 25000)
	w.run(60)
	w.at("V", 67.2692, 14.3653, 42)
	w.run(5)
	w.at("V", 67.275, 14.3653, 42)
	w.run(70)
	var l *Line
	for _, x := range w.e.S.Lines {
		if x.ID == "14" {
			l = x
		}
	}
	w.want("14")
	if got := w.e.Text(l, l.Says[0].Text); !strings.HasPrefix(got, "VENOM two zero one, Bodo") {
		t.Errorf("said %q", got)
	}
}

// Picked on the tab while the stations still follow Iron Hand's players.
func TestColdOpenPickedInMidMission(t *testing.T) {
	w := coldOpen(t, "command")
	iron, err := Load("../../stories/kola05_01_iron_hand.txt")
	if err != nil {
		t.Fatal(err)
	}
	old := NewEngine(iron, "command")
	w2 := &world{t: t, e: old, ids: map[string]string{}}
	old.Feed.Connected()
	old.Feed.Line("#0")
	w2.add("Midas 1-1", "Midas 1", jet, 69, 33, 26000)
	w2.add("VENOM 201 | X", "Venom 1", jet, 67.2692, 14.3653, 42)
	w2.run(300)
	next := NewEngine(w.e.S, "command")
	if !next.Follow(old) {
		t.Fatal("did not take over the feed")
	}
	w2.e = next
	next.Control(true, 7)
	w2.run(100)
	w2.want("1")
	w2.run(26*60 - 400 - 2)
	w2.want("")
	w2.run(4)
	w2.want("6") // by the mission's clock, though the story began at 300 s
}

// The script goes where pilots can read it.
func TestColdOpenGivesNothingAway(t *testing.T) {
	s, err := Load("../../stories/kola_wn01_cold_open.txt")
	if err != nil || !s.Hidden {
		t.Fatal(err, "the story must be hidden")
	}
	for _, l := range s.Lines {
		for _, y := range l.Says {
			for _, bad := range []string{"second", "sea", "ocean", "west", "ship", "vampire"} {
				for _, word := range strings.Fields(strings.ToLower(y.Text)) {
					if strings.Trim(word, ".,") == bad {
						t.Errorf("line %s says %q", l.ID, bad)
					}
				}
			}
		}
	}
}
