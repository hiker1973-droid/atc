package main

import (
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/vsfg7/atc/pkg/state"
)

// Night 2026-12-26 17:27:58: Raider 303 declared a fuel emergency 18 miles out
// and was told "number one, cleared straight in". 34 seconds later Raider 302
// reported overhead and got Charlie: the Charlie gate only looked for a jet
// inside a mile of the ship. Now nobody else gets Charlie, or may commence, in
// Case I until the emergency jet is down.
const (
	emergencyOnDeckFor = 30 * time.Second // on deck this long = trapped and out of the wires, not a touch-and-go
	emergencyLostFor   = 2 * time.Minute  // off radar this long after being seen = ejected, landed out or left
)

type emergencyJet struct {
	since, seen, onDeck time.Time
}

type emergencyHoldList struct {
	mu   sync.Mutex
	jets map[string]*emergencyJet
}

var emergencyHold = &emergencyHoldList{jets: map[string]*emergencyJet{}}

func (h *emergencyHoldList) add(callsign string, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.jets[callsign] = &emergencyJet{since: now}
}

func (h *emergencyHoldList) clear(callsign string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for cs := range h.jets {
		if matchesJet(callsign, []string{cs}) {
			delete(h.jets, cs)
		}
	}
}

// holds: callsign must wait for somebody else's emergency. A jet with an
// emergency of its own is never held.
func (h *emergencyHoldList) holds(callsign string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for cs := range h.jets {
		if matchesJet(callsign, []string{cs}) {
			return false
		}
	}
	return len(h.jets) > 0
}

// update drops the jets that are down, lost or timed out, and reports whether
// any emergency is still open. where says if a jet is on radar and on deck.
func (h *emergencyHoldList) update(now time.Time, where func(callsign string) (onRadar, onDeck bool)) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for cs, j := range h.jets {
		onRadar, onDeck := where(cs)
		if onRadar {
			j.seen = now
		}
		if !onDeck {
			j.onDeck = time.Time{}
		} else if j.onDeck.IsZero() {
			j.onDeck = now
		}
		why := ""
		switch {
		case !j.onDeck.IsZero() && now.Sub(j.onDeck) >= emergencyOnDeckFor:
			why = "on deck"
		case !j.seen.IsZero() && now.Sub(j.seen) >= emergencyLostFor:
			why = "off radar"
		case now.Sub(j.since) >= caseThreeApproachFor:
			why = "timed out"
		}
		if why != "" {
			delete(h.jets, cs)
			log.Info().Str("callsign", cs).Str("why", why).Msg("Marshal: emergency hold released")
		}
	}
	return len(h.jets) > 0
}

// holdStackForEmergency takes the emergency jet out of the stack (it is on its
// way in, and must not be offered Charlie once it is down) and puts a jet that
// already had Charlie back in the hold. others: somebody is left to tell.
func holdStackForEmergency(stack *state.MarshalStack, callsign string, now time.Time) (others bool) {
	emergencyHold.add(callsign, now)
	if _, ok := stack.GetAircraft(callsign); ok {
		stack.Remove(callsign)
		followAfterCommence(callsign, now)
	}
	for _, ac := range stack.GetAll() {
		if ac.Phase == "charlie" {
			stack.SetPhase(ac.Callsign, "holding")
		}
		others = true
	}
	return others
}
