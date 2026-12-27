package main

import (
	"strings"
	"testing"
	"time"
)

// The Day 2026-12-15 19:33-19:39 calls, plus the echo and readback cases.
func TestClassifyMarshalEmergency(t *testing.T) {
	cases := []struct {
		text string
		want marshalIntent
	}{
		{"Marshal Raider 303 declaring emergency.", marshalEmergency},
		{"Marshall, Raider 316 inbound 13 miles, emergency fuel.", marshalEmergency},
		{"All aircraft be advised, 316 is in emergency fuel, 6 miles out, and I'll be doing a straight-in approach.", marshalEmergency},
		{"316 inbound two miles straight in approach.", marshalEmergency},
		{"Marshal, Raider 302, mayday mayday, engine fire.", marshalEmergency},
		{"Marshal, Raider 302, request straight in.", marshalEmergency},
		{"Marshal, Raider 316, cancel emergency.", marshalEmergencyCancel},
		{"Marshal, Raider 316, no longer an emergency.", marshalEmergencyCancel},
		{"Roger, cleared straight in, Raider 316.", marshalNone},
		{"Copy straight in, 316.", marshalNone},
		{"Marshal, Raider 302, holding for the emergency aircraft.", marshalNone},
		{"Marshal, Raider 302, hold, emergency aircraft inbound, standing by for Charlie.", marshalNone},
		{"Marshal, Raider 302, holding, declaring emergency.", marshalEmergency},
		{"Marshal, Raider 319, see you at 10, state 3.9.", marshalNone},
		{"Marshal, Raider 302, 7 DME.", marshalNone},
	}
	for _, c := range cases {
		if got := classifyMarshalEmergency(strings.ToLower(c.text)); got != c.want {
			t.Errorf("%q: got %v want %v", c.text, got, c.want)
		}
	}
	// It wins over the DME report the 13-mile call used to become.
	if got := classifyMarshalCall("marshall, raider 316 inbound 13 miles, emergency fuel.", 0); got != marshalEmergency {
		t.Errorf("classifyMarshalCall: got %v", got)
	}
}

func TestUnaddressedEmergencyCallsign(t *testing.T) {
	cases := map[string]string{
		"All aircraft be advised, 316 is in emergency fuel, 6 miles out, and I'll be doing a straight-in approach.": "Raider 316",
		"316 inbound two miles straight in approach.":                                                              "Raider 316",
		"Raider 303 declaring emergency, fuel state 1.2.":                                                         "Raider 303",
		// Our own reply's echo, and calls for other stations.
		"Raider 316, Union Marshal, roger your emergency, you are number one, cleared straight in, contact paddles.": "",
		"Senaki Tower, Venom 203, declaring emergency.":                                                              "",
		"Command, Raider 302, declaring emergency.":                                                                  "",
		"Raider 319, see you at ten.":                                                                                "",
	}
	for text, want := range cases {
		if got := unaddressedEmergencyCallsign(text); got != want {
			t.Errorf("%q: got %q want %q", text, got, want)
		}
	}
}

func TestMarkEmergencyStraightIn(t *testing.T) {
	now := time.Now()
	clearStraightIn("Raider 399")
	if markEmergencyStraightIn("Raider 399", now) {
		t.Fatal("first call should not be 'again'")
	}
	if !matchesJet("Raider 399", straightInJets(now)) {
		t.Fatal("jet not on the straight-in list for Paddles")
	}
	if !markEmergencyStraightIn("Raider 399", now) {
		t.Fatal("second call should be 'again'")
	}
	clearStraightIn("Raider 399")
}
