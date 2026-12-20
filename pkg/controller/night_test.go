package controller

import (
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/vsfg7/atc/pkg/state"
)

// 2026-12-20, Night rig: Wilbur checked in with Kola Marshal 3h17m into the
// "01 Polar HighCirrus Twilight" mission (12 Jan, 09:30Z start) and got Case
// One in the dark. The ship was at 70.68 N, where the sun never rises that
// day: night, Case III. Bodo (67.3 N), the Marshal role's home field, does see
// a short day, and 12:47Z is under 30 min after its sunset - which is why the
// carrier roles look at the sun from the ship.
func TestIsNightKolaWinterAfternoon(t *testing.T) {
	af := airfield.ByICAO("ENBO")
	if af == nil {
		t.Fatal("ENBO not registered")
	}
	c := NewATCController("Union Marshal", af)
	c.SetSunAtCarrier(true)
	c.UpdateAnyPosition("CVN-72 ABE", "CVN_72", "Sea+Watercraft+AircraftCarrier", 19.4431, 70.6766, 60, 25, 52, 0)
	c.UpdateFlightConditions(37808, 21.6, false) // clear: weather alone says Case I
	c.SetMissionTime(time.Date(2015, 1, 12, 12, 47, 0, 0, time.UTC))
	if !c.IsNight() {
		t.Fatal("Kola carrier 12 Jan 12:47Z: want night")
	}
	if _, got := c.RefreshRecoveryCase(); got != state.CaseThree {
		t.Fatalf("recovery case = %v, want Case III", got)
	}

	// The same moment judged at Bodo is still dusk.
	c.SetSunAtCarrier(false)
	if c.IsNight() {
		t.Fatal("Bodo 12 Jan 12:47Z: under 30 min after sunset, want day")
	}
}

// Tower at Bodo, mid-January late afternoon: properly dark.
func TestIsNightBodoWinterEvening(t *testing.T) {
	c := NewATCController("Bodo Tower", airfield.ByICAO("ENBO"))
	c.UpdateFlightConditions(25000, 10, false)
	c.SetMissionTime(time.Date(2015, 1, 12, 15, 0, 0, 0, time.UTC))
	if !c.IsNight() {
		t.Fatal("Bodo 12 Jan 15:00Z: want night")
	}
}

// Kola midsummer: the sun is up at local midnight, so no night, Case I.
func TestIsNightKolaMidnightSun(t *testing.T) {
	c := NewATCController("Union Marshal", airfield.ByICAO("ENBO"))
	c.UpdateFlightConditions(54540, 43, false)
	c.SetMissionTime(time.Date(2015, 6, 21, 22, 0, 0, 0, time.UTC)) // ~01:00 local
	if c.IsNight() {
		t.Fatal("Kola midsummer midnight: want day")
	}
	if _, got := c.RefreshRecoveryCase(); got != state.CaseOne {
		t.Fatalf("recovery case = %v, want Case I", got)
	}
}

// No Tacview mission time yet: keep the --static-night flag.
func TestIsNightFallsBackToStaticFlag(t *testing.T) {
	c := NewATCController("Union Marshal", airfield.ByICAO("ENBO"))
	c.UpdateFlightConditions(25000, 10, true)
	if !c.IsNight() {
		t.Fatal("without mission time IsNight must follow the static flag")
	}
}
