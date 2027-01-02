package main

import (
	"strings"
	"testing"
)

func TestATISFog(t *testing.T) {
	st := &atisStation{Name: "Ramstein ATIS", ICAO: "ETAR", ILS: "ILS 110.75 runway two seven."}
	say := func(nm float64) string {
		return buildATISText(st, &atisState{altimeter: 30.08, windFrom: 240, windKts: 2, visNm: nm, activeRwy: "27"})
	}
	if got := say(1500 / 1852.0); !strings.Contains(got, "wind calm, visibility one mile in fog. Altimeter 30.08. Instrument conditions, expect an ILS approach. ") {
		t.Error(got)
	}
	if got := say(3.5); !strings.Contains(got, "visibility 4 miles.") || strings.Contains(got, "ILS approach") {
		t.Error(got)
	}
	clear := say(43)
	if strings.Contains(clear, "visibility") || clear != say(0) {
		t.Error(clear) // the same words as before: kept recordings still fit
	}
	a, b := &atisState{visNm: 43}, &atisState{visNm: 0.8}
	if a.weatherKey() == b.weatherKey() {
		t.Error("fog did not make a new ATIS")
	}
}
