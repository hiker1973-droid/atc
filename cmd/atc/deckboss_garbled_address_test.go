package main

import "testing"

// Kola 2026-12-01: Whisper heard "Deckboss" as these, and the calls went unanswered.
func TestDeckbossCallsignGarbledAddress(t *testing.T) {
	for in, want := range map[string]string{
		"Deckbox, Raider 035, Greenjet.":       "Raider 035",
		"Deck pass 032 GreenJet.":              "Raider 032",
		"Deck boss, Raider 302, green jet.":    "Raider 302",
		"Tech pass, Raider 319 under tension.": "Raider 319",
	} {
		if got := deckbossCallsign(in); got != want {
			t.Errorf("deckbossCallsign(%q) = %q, want %q", in, got, want)
		}
	}
}
