package main

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vsfg7/atc/pkg/state"
)

// Case II (operator 2026-12-04, Hoggit "Case 2 Landing": the Case III stack
// and approach until the ship is in sight, then the Case I pattern):
//
//   - Marshal holds behind the ship on the BRC reciprocal, angels 6 and up at
//     angels + 15 DME, one slot per altitude, with approach times.
//   - Commencing: platform, BRC, "report see you at ten".
//   - "See you at ten": report the initial; at the three mile initial the jet
//     goes to Paddles and flies the Case I pattern.
//   - "Negative visual" / "clara ship": that jet alone is taken down the Case
//     III final bearing (marshal_case3.go), with Paddles told it is straight in.

// instrumentStack: Case II and III hold behind the ship, Case I overhead.
func instrumentStack(c state.RecoveryCase) bool {
	return c == state.CaseTwo || c == state.CaseThree
}

// marshalRadial is the holding radial from the magnetic BRC: the reciprocal of
// the BRC in Case II, of the final bearing in Case III. 0 if the BRC is unknown.
func marshalRadial(c state.RecoveryCase, brc float64) int {
	if brc < 0 {
		return 0
	}
	deg := int(math.Round(brc)) + 180
	if c == state.CaseThree {
		deg -= marshalFinalBearingOffset
	}
	return (deg%360 + 360) % 360
}

// noVisualCalls are a Case II jet saying it cannot see the ship.
var noVisualCalls = []string{"negative visual", "not visual", "no visual", "negative see you",
	"clara ship", "clara mother", "clara the ship", "clara the boat", "no joy mother", "no joy on mother",
	"unable to see mother", "can't see mother", "cannot see mother"}

// straightIn: the Case II jets converted to the Case III final.
var straightIn = struct {
	sync.Mutex
	jets map[string]time.Time
}{jets: map[string]time.Time{}}

func setStraightIn(callsign string, now time.Time) {
	straightIn.Lock()
	straightIn.jets[callsign] = now
	straightIn.Unlock()
}

func clearStraightIn(callsign string) {
	straightIn.Lock()
	delete(straightIn.jets, callsign)
	straightIn.Unlock()
}

// straightInJets lists them for the dashboard, which is how Paddles hears.
func straightInJets(now time.Time) []string {
	straightIn.Lock()
	defer straightIn.Unlock()
	var out []string
	for cs, since := range straightIn.jets {
		if now.Sub(since) > caseThreeApproachFor {
			delete(straightIn.jets, cs)
			continue
		}
		out = append(out, cs)
	}
	sort.Strings(out)
	return out
}

// matchesJet: callsign names one of jets, by name or by its side number.
func matchesJet(callsign string, jets []string) bool {
	digits := digitsIn(callsign)
	for _, j := range jets {
		d := digitsIn(j)
		if strings.EqualFold(j, callsign) || (len(d) >= 3 && strings.Contains(digits, d)) {
			return true
		}
	}
	return false
}
