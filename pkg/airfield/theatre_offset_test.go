package airfield

import (
	"testing"
	"time"
)

// Measured on the rigs 2026-12-20: Kola Night miz (21:30 local start) read
// 20:03Z at 23:03 local; Caucasus VFR 8 (10:00 start) read 07:52Z at 11:52.
func TestMissionUTCOffsetMeasured(t *testing.T) {
	for _, c := range []struct {
		icao string
		want time.Duration
	}{
		{"ENBO", 3 * time.Hour}, // Kola Marshal's field
		{"UGKO", 4 * time.Hour}, // Kobuleti, Caucasus
	} {
		if got := MissionUTCOffset(TheatreOfICAO(c.icao)); got != c.want {
			t.Errorf("%s (%s): offset %v, want %v", c.icao, TheatreOfICAO(c.icao), got, c.want)
		}
	}
}
