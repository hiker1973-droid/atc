package main

import (
	"regexp"
	"sync"
	"time"
)

// A pilot call Whisper garbled past recognition ("Deck pass 032 GreenJet",
// "MACV035, GreenJet" - Kola 2026-12-01) used to be dropped in silence, and the
// pilot sat on the deck not knowing whether Deckboss had heard. Now a call that
// is clearly a request (a Deckboss trigger phrase plus a modex-like number) but
// is not address-led gets "Deckboss, say again."
//
// Deckboss's own replies contain the same trigger words ("call green jet",
// "shooter's discretion"), so the caller must rule out our own echo first
// (isOwnEcho) and the reply is rate-limited.

const deckbossSayAgainCooldown = 20 * time.Second

var (
	deckbossModexRe = regexp.MustCompile(`\d{3}`)

	sayAgainMu   sync.Mutex
	sayAgainLast time.Time
)

// deckbossGarbledRequest reports whether lower (a lower-cased transcript that
// is not address-led) is a Deckboss request that lost its address.
func deckbossGarbledRequest(lower string) bool {
	if !deckbossModexRe.MatchString(lower) {
		return false
	}
	return containsAny(lower, "green jet", "greenjet", "request taxi", "requesting taxi", "ready for taxi",
		"ready to taxi", "startup", "start up", "start-up", "request start", "requesting start",
		"engine start", "ready to start", "brc check", "check brc", "request brc", "requesting brc") ||
		(containsAny(lower, "tension", "ready") && containsAny(lower, "cat"))
}

// deckbossSayAgainDue is true at most once per deckbossSayAgainCooldown.
func deckbossSayAgainDue(now time.Time) bool {
	sayAgainMu.Lock()
	defer sayAgainMu.Unlock()
	if now.Sub(sayAgainLast) < deckbossSayAgainCooldown {
		return false
	}
	sayAgainLast = now
	return true
}
