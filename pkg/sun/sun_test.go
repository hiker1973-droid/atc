package sun

import (
	"math"
	"testing"
	"time"
)

func utc(y int, m time.Month, d, hh, mm int) time.Time {
	return time.Date(y, m, d, hh, mm, 0, 0, time.UTC)
}

// Spot checks against published solar positions (NOAA calculator), +-1 degree.
func TestElevationDeg(t *testing.T) {
	cases := []struct {
		name     string
		t        time.Time
		lat, lon float64
		want     float64
	}{
		// Equinox noon at the equator / Greenwich: sun nearly overhead.
		{"equator equinox noon", utc(2015, 3, 20, 12, 7), 0, 0, 89.6},
		// Dubai, June solstice, local noon ~08:20 UTC: ~88.
		{"Dubai June noon", utc(2015, 6, 21, 8, 20), 25.25, 55.36, 88.2},
		// Tromso, December solstice noon: deep polar night, about -2.9.
		{"Tromso Dec noon", utc(2015, 12, 21, 10, 50), 69.65, 18.96, -2.9},
		// Tromso midnight in June: midnight sun, 23.44-(90-69.65) = +3.1
		// (geometric, no refraction).
		{"Tromso June midnight", utc(2015, 6, 21, 22, 45), 69.65, 18.96, 3.1},
	}
	for _, c := range cases {
		got := ElevationDeg(c.t, c.lat, c.lon)
		if math.Abs(got-c.want) > 1.0 {
			t.Errorf("%s: elevation %.2f, want %.1f", c.name, got, c.want)
		}
	}
}

// The case that started this: Kola Training "01 Polar HighCirrus Twilight"
// (12 Jan, start 12:30 local = 09:30 UTC). Wilbur checked in with Marshal
// 3h17m in, carrier at 70.68 N 19.44 E. The sun never rises there that day,
// so it is night all day and Marshal must run Case III.
func TestIsNightKolaPolarTwilight(t *testing.T) {
	const lat, lon = 70.6766, 19.4431
	for _, tt := range []time.Time{
		utc(2015, 1, 12, 9, 30),  // mission start
		utc(2015, 1, 12, 10, 50), // solar noon
		utc(2015, 1, 12, 12, 47), // Wilbur's check-in
	} {
		if !IsNight(tt, lat, lon) {
			t.Errorf("%s: want night (polar night), elevation %.2f", tt, ElevationDeg(tt, lat, lon))
		}
	}
}

func TestIsNightMidnightSun(t *testing.T) {
	// Kola "07 Summer High MidnightSun": sun up round the clock.
	for h := 0; h < 24; h++ {
		tt := utc(2015, 6, 21, h, 0)
		if IsNight(tt, 69.3, 16.1) {
			t.Errorf("%s: midnight sun must never be night", tt)
		}
	}
}

func TestIsNightGulf(t *testing.T) {
	// Dubai, 1 June 2015: sunrise ~01:30 UTC, sunset ~14:57 UTC.
	const lat, lon = 25.25, 55.36
	checks := []struct {
		t     time.Time
		night bool
	}{
		{utc(2015, 6, 1, 8, 0), false},   // midday
		{utc(2015, 6, 1, 15, 10), false}, // 13 min after sunset: not yet
		{utc(2015, 6, 1, 15, 40), true},  // 43 min after sunset
		{utc(2015, 6, 1, 20, 0), true},   // midnight local
		{utc(2015, 6, 1, 0, 50), true},   // 40 min before sunrise
		{utc(2015, 6, 1, 1, 15), false},  // 15 min before sunrise: day rules
	}
	for _, c := range checks {
		if got := IsNight(c.t, lat, lon); got != c.night {
			t.Errorf("%s: IsNight=%v want %v (elev %.2f)", c.t, got, c.night, ElevationDeg(c.t, lat, lon))
		}
	}
}
