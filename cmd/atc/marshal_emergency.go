package main

import (
	"regexp"
	"strings"
	"time"

	"github.com/vsfg7/atc/pkg/controller"
)

// Day 2026-12-15 19:33-19:39: "Marshal Raider 303 declaring emergency" was an
// intent miss, "Marshall, Raider 316 inbound 13 miles, emergency fuel" got
// only "contact 13 DME, continue", and his "All aircraft be advised, 316 is in
// emergency fuel ... straight-in approach" was dropped as not addressed to
// Marshal. Baron trapped straight in at 19:39 and Paddles never graded it: in
// Case I a pass only starts after a downwind leg.
//
// Now an emergency (or a straight-in request) gets "roger your emergency,
// cleared straight in, BRC, contact Paddles", and the jet goes on the
// straight-in list, which tells Paddles to grade it like a Case III final.

// emergencyDeclaredRe: emergency, mayday, pan pan, IFE.
var emergencyDeclaredRe = regexp.MustCompile(`\bemergency\b|\bmay ?day\b|\bpan[\s-]?pan\b|\bife\b|\bi[ .-]f[ .-]e\b`)

// straightInAskRe: a jet asking for, or announcing, a straight-in.
var straightInAskRe = regexp.MustCompile(`\bstraight[\s-]?in\b`)

// emergencyCancelRe: the emergency is over.
var emergencyCancelRe = regexp.MustCompile(`\b(?:cancel(?:l?ing|l?ed)?|terminat(?:e|ing)|no longer)\b.{0,30}\bemergency\b|\bemergency\b.{0,20}\b(?:cancel(?:l?ed)?|terminated)\b`)

// emergencyFirmRe: words that mean the call really declares something, even
// with "roger" or "copy" in it.
var emergencyFirmRe = regexp.MustCompile(`\bdeclar(?:e|es|ed|ing)\b|\bmay ?day\b|\bpan[\s-]?pan\b|\bemergency fuel\b`)

// emergencyOtherRe: a held jet reading back the hold for somebody else's
// emergency ("302 holding for the emergency aircraft").
var emergencyOtherRe = regexp.MustCompile(`\bhold(?:ing)?\b.{0,30}\bemergency\b|\bemergency (?:aircraft|traffic) inbound\b`)

// classifyMarshalEmergency reports whether the call declares an emergency or
// asks for a straight-in (marshalEmergency), cancels one
// (marshalEmergencyCancel), or neither (marshalNone). A readback of Marshal's
// own "cleared straight in" is not a new request.
func classifyMarshalEmergency(lower string) marshalIntent {
	if emergencyCancelRe.MatchString(lower) {
		return marshalEmergencyCancel
	}
	if !emergencyDeclaredRe.MatchString(lower) && !straightInAskRe.MatchString(lower) {
		return marshalNone
	}
	if !emergencyFirmRe.MatchString(lower) &&
		(emergencyOtherRe.MatchString(lower) || containsAny(lower, "roger", "copy", "wilco", "cleared straight", "clear straight")) {
		return marshalNone
	}
	return marshalEmergency
}

// unaddressedEmergencyCallsign accepts an emergency call that left out
// "Marshal" ("All aircraft be advised, 316 is in emergency fuel"). Our own
// replies carry "Union Marshal" / "roger", so their echo stays out, and a call
// for another station is left alone.
func unaddressedEmergencyCallsign(text string) string {
	lower := strings.ToLower(controller.NameCommand(text))
	if classifyMarshalEmergency(lower) != marshalEmergency ||
		containsAny(lower, "marshal", "union", "onion", "roger", "copy", "paddles", "deckboss", "tower", "command", "darkstar", "overlord") {
		return ""
	}
	rest := normalizeCallsignLocal(text)
	for _, m := range callsignTokenRe.FindAllStringSubmatch(rest, -1) {
		if notCallsignWords[strings.ToLower(m[1])] || notEmergencyCallsignWords[strings.ToLower(m[1])] {
			continue
		}
		digits := strings.NewReplacer(" ", "", "-", "").Replace(m[2])
		if len(digits) < 2 {
			continue
		}
		return strings.ToUpper(m[1][:1]) + m[1][1:] + " " + digits
	}
	if m := bareModexAnywhereRe.FindStringSubmatch(rest); m != nil {
		return "Raider " + m[1]
	}
	return ""
}

// notEmergencyCallsignWords are words before a number in an emergency call
// that are not a callsign ("state 2", "fuel 1.2", "souls 1").
var notEmergencyCallsignWords = map[string]bool{
	"fuel": true, "souls": true, "soul": true, "state": true, "out": true,
	"inbound": true, "approach": true, "emergency": true, "advised": true,
	"aircraft": true, "with": true, "about": true, "have": true,
}

// bareModexAnywhereRe: a three-digit modex standing alone ("316 is in
// emergency fuel"), not part of a longer number or a decimal.
var bareModexAnywhereRe = regexp.MustCompile(`(?:^|[^\d.])(\d{3})(?:[^\d.]|$)`)

// markEmergencyStraightIn puts the jet on the straight-in list for Paddles and
// reports whether it was already there (the short reply).
func markEmergencyStraightIn(callsign string, now time.Time) (again bool) {
	again = matchesJet(callsign, straightInJets(now))
	setStraightIn(callsign, now)
	return again
}
