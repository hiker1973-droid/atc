package story

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The dashboard lists only the missions being run: no 1988, and not the older
// 2005 story that is still on the server.
func TestOnlyCurrentStoriesListed(t *testing.T) {
	dir := t.TempDir()
	files, _ := filepath.Glob("../../stories/*.txt")
	for _, f := range files {
		b, _ := os.ReadFile(f)
		os.WriteFile(filepath.Join(dir, filepath.Base(f)), b, 0644)
		if filepath.Base(f) == "germany05_01_iron_hand_v14.txt" {
			os.WriteFile(filepath.Join(dir, "germany05_01_iron_hand.txt"), []byte(strings.Replace(string(b), "replaces:", "# ", 1)), 0644)
		}
	}
	all, errs := Dir(dir)
	var ids []string
	for _, s := range all {
		ids = append(ids, s.ID)
	}
	if got := strings.Join(ids, " "); len(errs) > 0 || got != "germany05_01_iron_hand_v14 germany05_02_ramstein_raid kola05_01_iron_hand kola_wn01_cold_open" {
		t.Fatalf("listed %q, errors %v", got, errs)
	}
}

// Germany 2005 v1.5 flown through: two targets open the gap, not four.
func TestGermany2005IronHand(t *testing.T) {
	s, err := Load("../../stories/germany05_01_iron_hand_v14.txt")
	if err != nil {
		t.Fatal(err)
	}
	fly := func(v14 bool) *world {
		w := &world{t: t, e: NewEngine(s, "command"), ids: map[string]string{}}
		w.e.Feed.Connected()
		w.e.Feed.Line("#0")
		w.e.Control(true, 1)
		w.add("SAM SA-11 NORTH-1", "SAM SA-11 NORTH", sam, 50.95, 10.3, 900)
		w.add("SAM SA-15 GOTHA-1", "SAM SA-15 GOTHA", sam, 50.95, 10.7, 900)
		if v14 {
			w.add("HAWG 5-1", "HAWG 5", jet, 50.8, 9.7, 5000)
		}
		w.add("Raider 302| Jedi", "RAIDER 1", jet, 49.4369, 7.6003, 780)
		w.ids["R"] = w.ids["Raider 302| Jedi"]
		w.run(150)
		return w
	}
	fly(false).want("") // the four-target mission
	w := fly(true)
	w.want("1")
	w.at("R", 49.9, 8.4, 15000)
	w.run(125)
	w.want("9")
	w.at("R", 50.86, 9.60, 20000)
	w.run(60)
	w.want("11 2")
	w.kill("SAM SA-15 GOTHA-1")
	w.run(10)
	w.want("14")
	w.kill("SAM SA-11 NORTH-1")
	w.run(130)
	w.want("17 19 18") // SA-11 last: the Frogfoots come west now
	w.at("R", 49.6, 8.0, 9000)
	w.run(3)
	w.want("21")
}
