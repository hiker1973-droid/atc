package main

import "testing"

func TestSwitchingToField(t *testing.T) {
	// Day 2026-12-01 20:00, twice unanswered.
	if !isSwitchingToField("command, venom 2-0-0 is switching over to sanaki tower.") {
		t.Error("switching to tower not matched")
	}
	for _, s := range []string{"command, raider 302, switching to command", "command, raider 302, pushing alpha", "command, raider 302, request tower"} {
		if isSwitchingToField(s) {
			t.Errorf("%q matched", s)
		}
	}
}
