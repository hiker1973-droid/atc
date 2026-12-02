package controller

import (
	"fmt"

	"github.com/rs/zerolog/log"
)

// SquawkInfo is what the IFF roster (cmd/atc/iff_roster.go) knows about the
// radio a call came from. Assigned "" = not on the roster (or no roster).
type SquawkInfo struct {
	Assigned string // roster Mode 3, "1507"
	Current  string // live Mode 3 from SRS, "" when off or not reported
	Reported bool   // SRS has sent an IFF block for this client
	Unit     string // DCS unit type, "FA-18C_hornet"
	Pilot    string // roster label, for the log
}

// SetSquawkFn wires in the roster lookup. Startup approval and the taxi
// clearance then end with "Squawk <code>." when a rostered pilot is not on
// their assigned code. nil = off.
func (c *ATCController) SetSquawkFn(fn func(origin string) SquawkInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.squawkFn = fn
}

// squawkSuffix is " Squawk one five zero seven." for a rostered pilot not on
// their code, else "". Hornets only report the code while the UFC IFF page
// is up, so a Hornet with nothing reported is given the code too.
// Caller holds c.mu (HandleRequest).
func (c *ATCController) squawkSuffix(req *ATCRequest, when string) string {
	fn := c.squawkFn
	if fn == nil || req == nil || req.Origin == "" {
		return ""
	}
	info := fn(req.Origin)
	if info.Assigned == "" || info.Current == info.Assigned {
		return ""
	}
	log.Info().Str("callsign", req.Callsign).Str("pilot", info.Pilot).Str("assigned", info.Assigned).
		Str("current", info.Current).Bool("reported", info.Reported).Str("unit", info.Unit).Str("at", when).
		Msg("IFF roster - squawk assigned")
	return " " + c.composer.Squawk(info.Assigned)
}

// emergencySquawk is " Squawk seven seven zero zero." for a declared
// emergency (operator 2026-11-29: "if a pilot declares a emergency you need
// to tell them to squawk 7700"), unless SRS shows the jet already on 7700.
// Caller holds c.mu (HandleRequest).
func (c *ATCController) emergencySquawk(req *ATCRequest) string {
	if fn := c.squawkFn; fn != nil && req != nil && req.Origin != "" {
		if fn(req.Origin).Current == "7700" {
			return ""
		}
	}
	return " " + c.composer.Squawk("7700")
}

// isSquawkRequest: the pilot is asking for their code (Day 2026-12-01 19:02,
// Venom 200, twice answered "say again your request"). A taxi or startup call
// that also mentions it keeps its own reply, which carries the code.
func isSquawkRequest(lower string) bool {
	return containsAny(lower, "request squawk", "requests squawk", "requesting squawk", "request a squawk",
		"what squawk", "what's my squawk", "what is my squawk", "which squawk", "say squawk", "say my squawk",
		"confirm squawk", "need a squawk", "squawk code") &&
		!containsAny(lower, "taxi", "start")
}

// squawkReply reads the roster code, whether or not the jet is already on it.
// Caller holds c.mu (HandleRequest).
func (c *ATCController) squawkReply(req *ATCRequest) string {
	if fn := c.squawkFn; fn != nil && req.Origin != "" {
		if info := fn(req.Origin); info.Assigned != "" {
			return fmt.Sprintf("%s, %s, %s", req.Callsign, c.airfieldCallsign, c.composer.Squawk(info.Assigned))
		}
	}
	return fmt.Sprintf("%s, %s, no code assigned, squawk as briefed.", req.Callsign, c.airfieldCallsign)
}
