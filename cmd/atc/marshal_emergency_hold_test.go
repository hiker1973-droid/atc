package main

import (
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/state"
)

// Night 2026-12-26 17:27: Raider 303 emergency, Raider 302 in the stack.
func TestEmergencyHoldsStack(t *testing.T) {
	now := time.Now()
	t.Cleanup(func() { emergencyHold.clear("Raider 303") })
	stack := state.NewMarshalStack()
	stack.Enqueue("Raider 302", 4.0)
	stack.Enqueue("Raider 303", 1.7)
	stack.SetPhase("Raider 302", "charlie")

	if !holdStackForEmergency(stack, "Raider 303", now) {
		t.Fatal("Raider 302 is in the stack and should be told to hold")
	}
	if _, ok := stack.GetAircraft("Raider 303"); ok {
		t.Error("the emergency jet is still in the stack: it would be given Charlie after it traps")
	}
	if ac, _ := stack.GetAircraft("Raider 302"); ac.Phase != "holding" {
		t.Errorf("Raider 302 phase %q, want holding", ac.Phase)
	}
	if !emergencyHold.holds("Raider 302") {
		t.Error("Raider 302 not held")
	}
	if emergencyHold.holds("Raider 303") {
		t.Error("the emergency jet is held for itself")
	}
	emergencyHold.clear("Raider 303") // "cancel emergency"
	if emergencyHold.holds("Raider 302") {
		t.Error("still held after the cancel")
	}
}

func TestEmergencyHoldRelease(t *testing.T) {
	now := time.Now()
	at := func(radar, deck bool) func(string) (bool, bool) {
		return func(string) (bool, bool) { return radar, deck }
	}
	h := &emergencyHoldList{jets: map[string]*emergencyJet{}}
	h.add("Raider 303", now)
	step := func(sec int, radar, deck, want bool, what string) {
		t.Helper()
		if got := h.update(now.Add(time.Duration(sec)*time.Second), at(radar, deck)); got != want {
			t.Errorf("%s: open=%v, want %v", what, got, want)
		}
	}
	step(10, true, false, true, "inbound")
	step(300, true, true, true, "touchdown")
	step(310, true, false, true, "bolter")
	step(500, true, true, true, "second touchdown")
	step(520, true, true, true, "still in the wires")
	step(530, true, true, false, "trapped and clear")

	h.add("Raider 303", now)
	step(10, true, false, true, "seen")
	step(120, false, false, true, "off radar under two minutes")
	step(131, false, false, false, "lost")

	h.add("Raider 303", now) // never matched on radar: only the cap ends it
	step(600, false, false, true, "never seen")
	step(int(caseThreeApproachFor/time.Second), false, false, false, "timed out")
}
