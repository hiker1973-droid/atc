package main

import (
	"strings"
	"testing"

	"github.com/paulmach/orb"
)

// Calls missed or mangled in the Day and Night logs of 2026-12-21 and 22.

func TestDeckbossCallsignFromLogs(t *testing.T) {
	for in, want := range map[string]string{
		"319 airborne.":                              "Raider 319",
		"3 of 7 airborne.":                           "Raider 307",
		"Raider 319 airborne.":                       "Raider 319",
		"Deck boss header 319, green jet.":           "Raider 319",
		"Stack boss, Raider 302 current BRC.":        "Raider 302",
		"Deck boss, Raider 303, airborne.":           "Raider 303",
		"Deck boss Ray 303, under tension on Cat 1.": "Ray 303",
	} {
		if got := deckbossCallsign(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestDeckbossTensionOnCat(t *testing.T) {
	for _, in := range []string{
		"deck boss, raider 303, attention, i got one.",
		"deck boss raider 303, enter attention on account 1.",
		"deck boss, raider 303, under tension.",
	} {
		if !deckbossTensionOnCat(in, true, true) {
			t.Errorf("%q from the jet on the cat is not an under-tension call", in)
		}
		if deckbossTensionOnCat(in, false, true) || deckbossTensionOnCat(in, true, false) {
			t.Errorf("%q answered without the address or without a cat", in)
		}
	}
	if deckbossTensionOnCat("deck boss, raider 303, radio check.", true, true) {
		t.Error("radio check read as under tension")
	}
}

func TestCommandMagnumAndSigningOut(t *testing.T) {
	store := newTacviewPositions()
	store.Set("Raider 303", orb.Point{41.6, 42.0})
	for in, want := range map[string]string{
		"Command, Raider 303, Magnum SA-6.":            "Magnum",
		"Command Raider 303, signing out for the Abe.": "switching approved",
		"Command, Raider 303, signing off.":            "switching approved",
	} {
		cs := joinCallsignDigits(extractCallsignSkippingAddress(in, commandAddresses...))
		got := commandReply(in, cs, "Command", store)
		if !strings.HasPrefix(got, "Raider 303, Command, ") || !strings.Contains(got, want) {
			t.Errorf("%q: %q, want it to contain %q", in, got, want)
		}
	}
}

func TestPaddlesBareAB(t *testing.T) {
	for in, want := range map[string]bool{
		"303 AB.":                           true,
		"Raider 303, AB":                    true,
		"303 abeam":                         true,
		"303, about a mile.":                false,
		"Raider 303, state 5.4, about done": false,
	} {
		if got := lsoAbeamRe.MatchString(in); got != want {
			t.Errorf("%q: abeam=%v want %v", in, got, want)
		}
	}
}
