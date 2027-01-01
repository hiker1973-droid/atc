package story

import (
	"strings"
	"testing"
)

// Keystone clears Hammer in when the SA-11 dies, only with Hammer 1-1 in the air.
func TestHammerClearedWhenSA11Dies(t *testing.T) {
	for file, home := range map[string][2]float64{"germany05_01_iron_hand_v14": {49.4369, 7.6003}, "kola05_01_iron_hand": {67.2692, 14.3653}} {
		for name, c := range map[string]struct {
			inMission, upBefore, upAfter, lost, sa15 bool
			want                                     bool
		}{
			"airborne":              {inMission: true, upBefore: true, want: true},
			"SA-15 died instead":    {inMission: true, upBefore: true, sa15: true},
			"still on the ground":   {inMission: true},
			"takes off in time":     {inMission: true, upAfter: true, want: true},
			"shot down before":      {inMission: true, upBefore: true, lost: true},
			"older mission, no A-6": {},
		} {
			t.Run(file+"/"+name, func(t *testing.T) {
				s, err := Load("../../stories/" + file + ".txt")
				if err != nil {
					t.Fatal(err)
				}
				w := &world{t: t, e: NewEngine(s, "command"), ids: map[string]string{}}
				w.e.Feed.Connected()
				w.e.Feed.Line("#0")
				w.e.Control(true, 1)
				for i, u := range s.sets["radars"] {
					w.add(u, u[:len(u)-2], sam, home[0]+2, home[1]+4+float64(i), 1000)
				}
				w.add("HAWG 5-1", "HAWG 5", jet, home[0]+1, home[1]+3, 5000)
				w.add("Raider 302| Jedi", "RAIDER 1", jet, home[0], home[1], 42)
				if c.inMission {
					w.add("HAMMER 1-1", "HAMMER 1", jet, home[0], home[1], 42)
				}
				w.run(60)
				if c.upBefore {
					w.at("HAMMER 1-1", home[0]+0.5, home[1]+1, 15000)
				}
				w.run(60)
				if c.lost {
					w.kill("HAMMER 1-1")
				}
				w.run(20)
				w.said = nil
				if c.sa15 {
					w.kill(s.sets["radars"][1])
				} else {
					w.kill("SAM SA-11 NORTH-1")
				}
				w.run(13)
				if strings.Contains(strings.Join(w.said, " "), "25") {
					t.Error("cleared too early")
				}
				w.run(17)
				if c.upAfter {
					w.at("HAMMER 1-1", home[0]+0.5, home[1]+1, 15000)
				}
				w.run(200)
				if got := strings.Contains(" "+strings.Join(w.said, " ")+" ", " 25 "); got != c.want {
					t.Errorf("cleared %v, want %v; said %v, state %v", got, c.want, w.said, w.e.V.Lines)
				}
			})
		}
	}
}
