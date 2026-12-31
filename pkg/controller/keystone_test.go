package controller

import "testing"

func TestPushingKeystone(t *testing.T) {
	for _, call := range []string{
		"Andoya Tower, Raider 302, pushing command.", "Andoya Tower, Raider 302, pushing Keystone.",
		"Andoya Tower, Raider 302, switching to Keystone.", "Andoya Tower, Raider 302, push Key Stone.",
	} {
		req := ParseIntent(call, "Andoya Tower")
		if req == nil || req.Type != RequestPushingCommand || req.Callsign != "Raider 302" {
			t.Errorf("%q: %+v", call, req)
		}
	}
}
