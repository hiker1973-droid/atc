package main

import "testing"

func TestGoingDownIsADownCall(t *testing.T) {
	byNumber := func(n string) string { return "Raider " + n }
	for text, want := range map[string]bool{
		"302 going down":                      true,
		"Keystone, Raider 302 is going down.": true,
		"302 is down":                         true,
		"302 going down to angels 5":          false,
		"Keystone, 302 going down low":        false,
	} {
		if who, ok := downedCallsign(text, byNumber); ok != want || ok && who != "Raider 302" {
			t.Errorf("%q: %q %v, want %v", text, who, ok, want)
		}
	}
}

func TestTankerSpokenNumberAndBarePreContact(t *testing.T) {
	text := "Texaco three one, Raider three zero three, established port observation, moving to pre-contact position."
	if got := tankerCallsign(text); got != "Raider 303" {
		t.Errorf("callsign %q, want Raider 303", got)
	}
	n := newTankerNet("Texaco three one", func() int { return 20 }, func() int { return 280 })
	if n.Response(text, tankerCallsign(text)) == "" {
		t.Error("no answer to the established call")
	}
	n.Response("Texaco 3-1, Raider 302, established port observation.", "Raider 302")
	// Two jets on the tanker: bare, nobody knows who; with the radio's callsign put back, answered.
	if r := n.Response("Ready pre-contact.", ""); r != "" {
		t.Errorf("guessed %q", r)
	}
	again := "Raider 303, Ready pre-contact."
	if n.Response(again, tankerCallsign(again)) == "" {
		t.Error("no answer once the radio's callsign is known")
	}
}
