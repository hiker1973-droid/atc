package story

import "testing"

// Kola v1.7: RAIDER 3 and 4 are AI. Their takeoff sets off their own scene and
// is not the players' takeoff (scene 9).
func TestKolaAIRaiders(t *testing.T) {
	s, err := Load("../../stories/kola05_01_iron_hand.txt")
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, e: NewEngine(s, "command"), ids: map[string]string{}}
	w.e.Feed.Connected()
	w.e.Feed.Line("#0")
	w.e.Control(true, 1)
	w.add("SAM SA-11 NORTH-1", "SAM SA-11 NORTH", sam, 68.4, 22, 1500)
	w.add("SAM SA-15 KARESUANDO-1", "SAM SA-15 KARESUANDO", sam, 68.45, 22, 1500)
	w.add("HAWG 5-1", "HAWG 5", jet, 68.6, 21.3, 5000)
	w.add("Raider 302| Jedi", "RAIDER 1", jet, 67.2692, 14.3653, 42)
	w.add("RAIDER 3-1", "RAIDER 3", jet, 67.2692, 14.3653, 42)
	w.run(150)
	w.want("1")
	w.at("RAIDER 3-1", 67.4, 14.0, 9000)
	w.run(215)
	w.want("2 6")
}
