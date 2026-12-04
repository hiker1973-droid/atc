package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/composer"
	"github.com/vsfg7/atc/pkg/state"
)

func TestCaseIIWeather(t *testing.T) {
	for _, c := range []struct {
		ceil, vis float64
		night     bool
		want      state.RecoveryCase
	}{
		{0, 10, false, state.CaseOne}, {3000, 5, false, state.CaseOne},
		{2999, 10, false, state.CaseTwo}, {1000, 5, false, state.CaseTwo},
		{999, 10, false, state.CaseThree}, {5000, 4.9, false, state.CaseThree},
		{2000, 10, true, state.CaseThree},
	} {
		if got := state.ComputeRecoveryCase(c.ceil, c.vis, c.night); got != c.want {
			t.Errorf("ceil %v vis %v night %v: case %d, want %d", c.ceil, c.vis, c.night, got, c.want)
		}
	}
}

func TestCaseIIStack(t *testing.T) {
	if lo, _ := marshalAngelsBand(state.CaseTwo); lo != 6 {
		t.Errorf("lowest angels %d, want 6", lo)
	}
	if n := marshalPerAltitude(state.CaseTwo); n != 1 {
		t.Errorf("per altitude %d, want 1", n)
	}
	if r := marshalRadial(state.CaseTwo, 96); r != 276 {
		t.Errorf("Case II radial %d, want 276 (BRC reciprocal)", r)
	}
	if r := marshalRadial(state.CaseThree, 96); r != 267 {
		t.Errorf("Case III radial %d, want 267", r)
	}
}

func TestCaseIICalls(t *testing.T) {
	for text, want := range map[string]marshalIntent{
		"marshal raider 319 negative visual":                marshalNoVisual,
		"marshal raider 319, clara ship":                    marshalNoVisual,
		"marshal raider 319 negative see you at 10":         marshalNoVisual,
		"marshal raider 319 see you at 10":                  marshalSeeYouAtTen,
		"marshal raider 319 will report see you at 10":      marshalReadback,
		"marshal raider 319 three mile initial":             marshalInitial,
		"marshal raider 319 commencing, state 6.6":          marshalCommencing,
	} {
		if got := classifyMarshalCall(text, 0); got != want {
			t.Errorf("%q: intent %d, want %d", text, got, want)
		}
	}
}

func TestStraightInList(t *testing.T) {
	now := time.Now()
	setStraightIn("Raider 319", now)
	defer clearStraightIn("Raider 319")
	if !matchesJet("Raider 319 | Bob", straightInJets(now)) || matchesJet("Raider 302", straightInJets(now)) {
		t.Error("straight-in jet not matched by side number")
	}
	if len(straightInJets(now.Add(caseThreeApproachFor+time.Minute))) != 0 {
		t.Error("straight-in did not expire")
	}
}

// go test -run CaseIISample -v prints what Marshal says.
func TestCaseIISample(t *testing.T) {
	c := composer.NewATCComposer(marshalCallsign)
	for _, s := range []string{
		c.MarshalMarkingMomCase2("Raider 319", 6, 276, 23, 29.92, 2000, 10, 96, 12, 40, 270, true),
		c.MarshalCopyCommencingCase2("Raider 319", 6.6, 96, true),
		c.MarshalPlatformCase2("Raider 319", 96),
		c.MarshalSeeYouCase2("Raider 319", 0),
		c.MarshalNoVisualCase2("Raider 319", 87),
	} {
		fmt.Println(s)
		t.Log(s)
	}
}
