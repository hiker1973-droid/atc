package controller

import (
	"context"
	"strings"
	"testing"
)

// Calls flown at Senaki on Day, 2026-12-01.
func TestFlown20261201(t *testing.T) {
	cases := []struct {
		text, cs string
		typ      RequestType
	}{
		{"Senaki Tower, Venom 2-0-0 declaring a IFE, low fuel.", "Venom 200", RequestEmergency},
		{"Senaki Tower, Venom 200, declare an ISE.", "Venom 200", RequestEmergency},
		{"Senaki Tower, Venom 2-0-0, request squawk.", "Venom 200", RequestSquawk},
		{"Senaki Tower, what squawk do you want me to get?", "", RequestSquawk},
		{"Senaki Tower, Venom 200, request taxi, request squawk.", "Venom 200", RequestTaxiClear},
	}
	for _, c := range cases {
		req := ParseIntent(c.text, "Senaki Tower")
		if req == nil {
			t.Errorf("%q: not parsed", c.text)
			continue
		}
		if req.Type != c.typ || req.Callsign != c.cs {
			t.Errorf("%q: got type %d callsign %q, want %d %q", c.text, req.Type, req.Callsign, c.typ, c.cs)
		}
	}
	for _, s := range []string{"i'd wise up", "life support", "knife fight"} {
		if isIFE(s) {
			t.Errorf("%q read as an IFE", s)
		}
	}
}

func TestFlown20261201EmergencyAndSquawk(t *testing.T) {
	c, sent, _ := emergencyController(t)
	c.SetSquawkFn(func(string) SquawkInfo { return SquawkInfo{Assigned: "1506", Current: "0077", Reported: true} })
	say := func(text string) {
		req := ParseIntent(text, "Senaki Tower")
		req.Origin = "radio1"
		c.HandleRequest(context.Background(), req)
	}
	const unaddressed = "2-0-0 is declaring an emergency, low fuel."
	if c.UnaddressedEmergency(unaddressed, "Senaki Tower", "radio1") != nil {
		t.Error("unknown radio must be ignored")
	}
	say("Senaki Tower, Venom 200, request squawk.")
	if got := last(sent); !strings.Contains(got, "one five zero six") {
		t.Errorf("squawk -> %q", got)
	}
	say("Senaki Tower, what squawk do you want me to get?")
	if got := last(sent); !strings.Contains(got, "Venom 200") || !strings.Contains(got, "one five zero six") {
		t.Errorf("squawk with no callsign -> %q", got)
	}
	req := c.UnaddressedEmergency(unaddressed, "Senaki Tower", "radio1")
	if req == nil || req.Callsign != "Venom 200" || req.Type != RequestEmergency {
		t.Fatalf("unaddressed emergency -> %+v", req)
	}
	for _, s := range []string{"we are not declaring an emergency", "good copy, venom two"} {
		if c.UnaddressedEmergency(s, "Senaki Tower", "radio1") != nil {
			t.Errorf("%q treated as an emergency", s)
		}
	}
}
