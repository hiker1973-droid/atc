package story

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// world drives both engines with made-up Tacview lines.
type world struct {
	t    *testing.T
	e    *Engine
	now  float64
	said []string
	ids  map[string]string
	n    int
}

func newWorld(t *testing.T, station string) *world {
	w := &world{t: t, e: NewEngine(ironHand(t), station), ids: map[string]string{}}
	w.e.Feed.Connected()
	w.e.Feed.Line("#0")
	w.e.Control(true, 1)
	return w
}

func (w *world) add(name, group, typ string, lat, lon, altFt float64) {
	w.n++
	id := fmt.Sprintf("%x", w.n+256)
	w.ids[name] = id
	w.e.Feed.Line(fmt.Sprintf("%s,T=%f|%f|%f,Type=%s,Pilot=%s,Group=%s", id, lon, lat, altFt/3.28084, typ, name, group))
}

func (w *world) at(name string, lat, lon, altFt float64) {
	w.e.Feed.Line(fmt.Sprintf("%s,T=%f|%f|%f", w.ids[name], lon, lat, altFt/3.28084))
}
func (w *world) kill(name string) { w.e.Feed.Line("-" + w.ids[name]) }

// run lets sec mission seconds pass, saying whatever comes due.
func (w *world) run(sec int) {
	for i := 0; i < sec; i++ {
		w.now++
		w.e.Feed.Line(fmt.Sprintf("#%.0f", w.now))
		if l := w.e.Next(); l != nil {
			w.said = append(w.said, l.ID)
			w.e.Played(l.ID)
		}
	}
}

func (w *world) want(ids string) {
	w.t.Helper()
	var got []string
	for _, id := range w.said {
		if !strings.HasPrefix(id, "S") {
			got = append(got, id)
		}
	}
	if g := strings.Join(got, " "); g != ids {
		w.t.Errorf("said %q, want %q (state %v)", g, ids, w.e.V.Lines)
	}
	w.said = nil
}

const (
	jet = "Air+FixedWing"
	sam = "Ground+AntiAircraft"
)

func (w *world) setup() {
	w.add("SAM SA-6 NORTH-1", "SAM SA-6 NORTH", sam, 50.99, 10.39, 900)
	w.add("SAM SA-6 SOUTH-1", "SAM SA-6 SOUTH", sam, 50.89, 10.29, 900)
	w.add("SAM SA-3 GOTHA-1", "SAM SA-3 GOTHA", sam, 50.96, 10.64, 900)
	w.add("Raider 302| Jedi", "RAIDER 1", jet, 49.4415, 7.5978, 780)
	w.ids["R"] = w.ids["Raider 302| Jedi"]
}

func TestGapOpensAndHome(t *testing.T) {
	w := newWorld(t, "command")
	w.setup()
	w.run(150)
	w.want("1")
	w.at("R", 49.44, 8.0, 15000)
	w.run(130)
	w.want("9")
	w.at("R", 50.9, 9.8, 20000) // past the push point: V Corps gets its answer
	w.run(60)
	w.want("11 2")
	w.kill("SAM SA-6 NORTH-1")
	w.run(10)
	w.want("15")
	w.kill("SAM SA-6 SOUTH-1")
	w.run(10)
	w.want("16")
	w.kill("SAM SA-3 GOTHA-1")
	w.run(10)
	w.want("20")
	w.run(125)
	w.want("21")
	w.at("R", 49.6, 8.2, 9000)
	w.run(3)
	w.want("23")
	if got := w.e.Text(w.e.S.Lines[22], "{raider}, Keystone."); got != "Raider three zero two, Keystone." {
		t.Errorf("text %q", got)
	}
}

func TestTwoRadarsAtOnceSkipsTheCount(t *testing.T) {
	w := newWorld(t, "command")
	w.setup()
	w.run(150)
	w.want("1")
	w.kill("SAM SA-6 NORTH-1")
	w.kill("SAM SA-6 SOUTH-1")
	w.run(10)
	w.want("16")
	if w.e.V.Lines["15"].State != "skipped" {
		t.Errorf("line 15: %+v, want skipped", w.e.V.Lines["15"])
	}
}

// When the mission ends every unit leaves at once and the clock stops: that is
// not three dead radars.
func TestMissionEndIsNotAVictory(t *testing.T) {
	w := newWorld(t, "command")
	w.setup()
	w.run(150)
	w.want("1")
	for n := range w.ids {
		w.kill(n)
	}
	w.run(2)
	w.want("")
	w.now = 0 // the next mission
	w.e.Feed.Connected()
	w.e.Feed.Line("#0")
	w.setup()
	w.run(150)
	w.want("1") // told again from the top
}

func TestRestartKeepsItsPlace(t *testing.T) {
	w := newWorld(t, "command")
	w.setup()
	w.run(150)
	w.kill("SAM SA-6 NORTH-1")
	w.run(10)
	w.want("1 15")
	saved := w.e.Snapshot()

	n := newWorld(t, "command")
	n.e = NewEngine(ironHand(t), "command")
	n.e.Restore(saved)
	n.e.Control(true, 1)
	n.now = w.now + 30
	n.e.Feed.Connected()
	n.add("SAM SA-3 GOTHA-1", "SAM SA-3 GOTHA", sam, 50.96, 10.64, 900) // SOUTH died while we were down
	n.add("Raider 302| Jedi", "RAIDER 1", jet, 49.4415, 7.5978, 780)
	n.run(60)
	n.want("16")
}

func TestHawgLostOrGoneHome(t *testing.T) {
	for _, both := range []bool{false, true} {
		w := newWorld(t, "command")
		w.setup()
		w.run(150)
		w.add("HAWG 1-1", "HAWG 1", "Air+FixedWing", 50.9, 9.9, 3000)
		w.add("HAWG 1-2", "HAWG 1", "Air+FixedWing", 50.9, 9.9, 3000)
		w.run(30)
		w.want("1 13")
		w.kill("HAWG 1-2")
		if both {
			w.kill("HAWG 1-1")
		}
		w.run(20)
		if both {
			w.want("")
		} else {
			w.want("19")
		}
	}
}

func TestTowerWelcomesHome(t *testing.T) {
	w := newWorld(t, "tower")
	w.setup()
	w.run(100)
	w.at("R", 50.9, 10.0, 20000)
	w.run(5)
	w.at("R", 49.4378, 7.60, 790) // on the runway
	w.run(100)
	w.want("")
	w.at("R", 49.4415, 7.5978, 780) // on the ramp
	w.run(62)
	w.want("26")
}

func TestStoppedSaysNothingAndLateLinesAreDropped(t *testing.T) {
	w := newWorld(t, "command")
	w.e.Control(false, 1)
	w.setup()
	w.run(60)
	w.kill("SAM SA-6 NORTH-1")
	w.run(600)
	w.want("")
	w.e.Control(true, 2) // started ten minutes after the kill
	w.run(130)
	w.want("1")
}

func TestStartedInFlightSkipsTheRampTalk(t *testing.T) {
	w := newWorld(t, "command")
	w.e.Control(false, 1)
	w.setup()
	w.run(60)
	w.at("R", 49.44, 8.0, 15000)
	w.run(600)
	w.e.Control(true, 2)
	w.run(700)
	w.want("")
	if st := w.e.V.Lines["1"]; st.Why != "already airborne" {
		t.Errorf("line 1: %+v", st)
	}
}

// The 2005 Iron Hand can carry the same file name but has other SAMs.
func TestOtherMissionStaysSilent(t *testing.T) {
	w := newWorld(t, "command")
	w.add("SAM SA-11 NORTH-1", "SAM SA-11 NORTH", sam, 50.99, 10.39, 900)
	w.add("Raider 302| Jedi", "RAIDER 1", jet, 49.4415, 7.5978, 780)
	w.run(700)
	w.want("")
	if !w.e.WrongMission() {
		t.Error("not reported as the wrong mission")
	}
}

// A story picked while another is loaded needs no new Tacview connection.
func TestSwitchingStoryMidMission(t *testing.T) {
	w := newWorld(t, "command")
	w.setup()
	w.e.Control(false, 1)
	w.run(60)
	other := NewEngine(ironHand(t), "command")
	if !other.Follow(w.e) {
		t.Fatal("same players and home, feed not taken over")
	}
	w.e = other
	w.e.Control(true, 2)
	w.run(130)
	w.want("1")
}

// Every story file in the repo must load.
func TestStoryFiles(t *testing.T) {
	all, errs := Dir("../../stories")
	if len(all) == 0 || len(errs) > 0 {
		t.Fatalf("%d stories, errors %v", len(all), errs)
	}
}

func TestParseCatchesMistakes(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("../../stories/old", "germany_01_iron_hand.txt"))
	if err != nil {
		t.Fatal(err)
	}
	good := string(b)
	for _, c := range [][2]string{
		{"| after 20 +2:00", "| after 99 +2:00"}, {"dead radars 2", "dead radar 2"}, {"near push 16", "near posh 16"},
		{"pilot +2:00", "pilot 2:00"}, {"voice Colt 1-1: eric", ""}, {"== 2 |", "== 1 |"}, {"late 10:00", "late soon"},
	} {
		if !strings.Contains(good, c[0]) {
			t.Fatalf("test text %q not in the file", c[0])
		}
		if _, err := Parse(good[:strings.LastIndex(good, c[0])] + strings.Replace(good[strings.LastIndex(good, c[0]):], c[0], c[1], 1)); err == nil {
			t.Errorf("%q -> %q was accepted", c[0], c[1])
		}
	}
}
