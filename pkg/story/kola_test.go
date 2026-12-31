package story

import "testing"

// The Kola Iron Hand flown right through: four targets, home to Bodo.
func TestKolaIronHand(t *testing.T) {
	s, err := Load("../../stories/kola05_01_iron_hand.txt")
	if err != nil {
		t.Fatal(err)
	}
	for _, station := range []string{"command", "tower"} {
		w := &world{t: t, e: NewEngine(s, station), ids: map[string]string{}}
		w.e.Feed.Connected()
		w.e.Feed.Line("#0")
		w.e.Control(true, 1)
		say := func(command, tower string) {
			t.Helper()
			if station == "tower" {
				command = tower
			}
			w.want(command)
		}
		for i, u := range []string{"SAM SA-11 NORTH-1", "SAM SA-11 SOUTH-1", "SAM SA-15 KARESUANDO-1", "SAM SA-15 KARESUANDO-2"} {
			w.add(u, u[:len(u)-2], sam, 68.4+float64(i)/20, 22, 1500)
		}
		w.add("Raider 302| Jedi", "RAIDER 1", jet, 67.2692, 14.3653, 42)
		w.ids["R"] = w.ids["Raider 302| Jedi"]
		w.run(150)
		say("1", "")
		w.at("R", 67.6, 15.2, 15000)
		w.run(125)
		say("9", "")
		w.at("R", 68.73, 19.24, 24000)
		w.run(60)
		say("10 2", "")
		w.at("R", 68.47, 20.58, 24000)
		w.run(150)
		say("11", "3")
		w.add("RED SWEEP MiG-29-1", "RED SWEEP MiG-29", jet, 68.5, 23, 20000)
		w.add("HAWG 1-1", "HAWG 1", jet, 68.57, 21.4, 6000)
		w.run(25)
		say("12 13", "")
		w.kill("SAM SA-15 KARESUANDO-1")
		w.run(10)
		w.kill("SAM SA-11 NORTH-1")
		w.run(10)
		w.kill("SAM SA-11 SOUTH-1")
		w.run(10)
		say("15 16 17", "")
		w.kill("SAM SA-15 KARESUANDO-2")
		w.run(130)
		say("21 22", "")
		w.at("R", 67.5, 15.2, 9000)
		w.run(3)
		say("24", "")
		w.at("R", 67.2692, 14.3653, 42)
		w.run(5)
		w.at("R", 67.275, 14.3653, 42)
		w.run(70)
		say("", "27")
	}
}
