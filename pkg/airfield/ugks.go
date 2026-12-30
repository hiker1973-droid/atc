package airfield

import "github.com/paulmach/orb"

// UGKS is Senaki-Kolkhi, Georgia — Caucasus (Black Sea) theatre.
// Data from the vSFG-7 Black Sea AOR kneeboard (March 2026). Threshold coords
// are computed from field center + runway heading + length; verify against DCS
// before relying on the --position-check hold-short gate.
var UGKS = &Airfield{
	ICAO:            "UGKS",
	Name:            "Senaki",
	DCSName:         "Senaki-Kolkhi",
	Center:          orb.Point{42.04760, 42.24108}, // [lon, lat] — 31X (TSK) TACAN antenna
	ElevationFt:     43,
	MagVar:          7.5, // +7.5°E, DimOn 2020s value for the Caucasus map (operator 2026-09-19); wind, BRC, bearings
	PatternAltFt:    1500,
	TowerFreqMHz:    261.000,
	ApproachFreqMHz: 261.000,
	ATISFreqMHz:     234.000,
	DepartureDistNm: 7,
	DepartureAngels: 3,
	HandoffCallsign: "command",
	HandoffFreqMHz:  282.000,
	HandoffPreset:   "channel one",
	BreakDirections: map[string]string{
		"09": "left", // TODO verify pattern side against ramp location
		"27": "left",
	},
	// Operator 2026-10-16, off the Senaki Taxi Parking kneeboard page (003):
	// spots 1-58, "just assign a parking number".
	ParkingFirst: 1,
	ParkingLast:  58,
	// Operator 2026-10-16: "via Bravo then November if land on 27, Charlie
	// then November if land 09".
	ParkingVia: map[string]string{
		"27": "Bravo, then November",
		"09": "Charlie, then November",
	},
	// Operator 2026-10-16: "if 27 taxi via November", "if 09 then taxi via
	// November to Alpha".
	TaxiVia: map[string]string{
		"27": "November",
		"09": "November to Alpha",
	},
	RunwaySurveyed: true,
	RunwayPairs: []RunwayPair{
		{
			// Thresholds on the centreline measured from 1648 Tacview ground-roll
			// fixes (2026-10-16/18 recordings; median 2.4 m off the line): it
			// runs 100.7 true in lat/lon. The old points were laid off the
			// 095 DCS yaw - DCS's map grid is ~6 deg off true north here - and
			// sat 60-80 m south of the runway at the far end.
			Primary:    Runway{Designator: "09", MagneticHeading: 88.0, ThresholdLatLon: orb.Point{42.0342, 42.24277}},
			Reciprocal: Runway{Designator: "27", MagneticHeading: 268.0, ThresholdLatLon: orb.Point{42.0610, 42.23901}},
		},
	},
}
