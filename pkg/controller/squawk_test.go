package controller

import (
	"context"
	"strings"
	"testing"
)

func squawkCall(t *testing.T, info SquawkInfo, text string) string {
	t.Helper()
	c, sent := proactiveController(t)
	c.SetSquawkFn(func(origin string) SquawkInfo {
		if origin != "guid-1" {
			return SquawkInfo{}
		}
		return info
	})
	req := ParseIntent(text, "Test Tower")
	if req == nil {
		t.Fatalf("ParseIntent(%q) = nil", text)
	}
	req.Origin = "guid-1"
	c.HandleRequest(context.Background(), req)
	if len(*sent) == 0 {
		t.Fatal("nothing sent")
	}
	return (*sent)[len(*sent)-1]
}

func TestSquawkAtStartupAndTaxi(t *testing.T) {
	off := SquawkInfo{Assigned: "1507", Reported: true}
	if got := squawkCall(t, off, "Test Tower, Venom 203, request startup"); !strings.HasSuffix(got, "Squawk one five zero seven.") {
		t.Errorf("startup: %q", got)
	}
	if got := squawkCall(t, SquawkInfo{Assigned: "1507", Current: "7700"}, "Test Tower, Venom 203, request taxi"); !strings.HasSuffix(got, "Squawk one five zero seven.") {
		t.Errorf("taxi wrong code: %q", got)
	}
	if got := squawkCall(t, SquawkInfo{Assigned: "1507", Current: "1507"}, "Test Tower, Venom 203, request taxi"); strings.Contains(got, "Squawk") {
		t.Errorf("taxi on code: %q", got)
	}
	if got := squawkCall(t, SquawkInfo{}, "Test Tower, Venom 203, request taxi"); strings.Contains(got, "Squawk") {
		t.Errorf("not rostered: %q", got)
	}
}

func TestEmergencySquawk7700(t *testing.T) {
	if got := squawkCall(t, SquawkInfo{}, "Test Tower, Venom 203, mayday mayday, engine fire"); !strings.HasSuffix(got, "Squawk seven seven zero zero.") {
		t.Errorf("mayday, unrostered: %q", got)
	}
	if got := squawkCall(t, SquawkInfo{Assigned: "1507", Current: "1507"}, "Test Tower, Venom 203, declaring an emergency"); !strings.HasSuffix(got, "Squawk seven seven zero zero.") {
		t.Errorf("emergency on roster code: %q", got)
	}
	if got := squawkCall(t, SquawkInfo{Current: "7700", Reported: true}, "Test Tower, Venom 203, mayday"); strings.Contains(got, "Squawk") {
		t.Errorf("already 7700: %q", got)
	}
}
