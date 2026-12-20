// Package sun works out where the sun is for a place and time, so roles can
// tell day from night from the mission clock instead of a fixed hour window.
//
// The old rule (night = local 18:00-06:00 at the Persian Gulf's UTC offset)
// was wrong away from the Gulf: on 2026-12-20 a Kola mission set on 12 January
// at 70.7 N was dark all afternoon but Marshal called Case One, because the
// clock read 15:45.
package sun

import (
	"math"
	"time"
)

// HorizonDeg is the sun's centre elevation at sunrise/sunset, allowing for
// refraction and the sun's radius (the standard -0.833 degrees).
const HorizonDeg = -0.833

// NightMargin is how long after sunset night starts and how long before
// sunrise it ends: the carrier rule (Case III from 30 minutes after sunset to
// 30 minutes before sunrise).
const NightMargin = 30 * time.Minute

// ElevationDeg returns the sun's elevation in degrees above the horizon at
// lat/lon (degrees, north and east positive) at time t. NOAA's low-precision
// solar position: good to well under a degree, which is plenty here.
func ElevationDeg(t time.Time, lat, lon float64) float64 {
	t = t.UTC()
	// Days since J2000.0 (2000-01-01 12:00 UTC).
	d := float64(t.Unix()-946728000) / 86400.0

	rad := math.Pi / 180
	g := math.Mod(357.529+0.98560028*d, 360) * rad           // mean anomaly
	q := math.Mod(280.459+0.98564736*d, 360)                 // mean longitude, deg
	l := (q + 1.915*math.Sin(g) + 0.020*math.Sin(2*g)) * rad // ecliptic longitude
	e := (23.439 - 0.00000036*d) * rad                       // obliquity

	ra := math.Atan2(math.Cos(e)*math.Sin(l), math.Cos(l))
	dec := math.Asin(math.Sin(e) * math.Sin(l))

	// Greenwich mean sidereal time, degrees.
	gmst := math.Mod(280.46061837+360.98564736629*d, 360)
	ha := (gmst+lon)*rad - ra // local hour angle

	phi := lat * rad
	sinEl := math.Sin(phi)*math.Sin(dec) + math.Cos(phi)*math.Cos(dec)*math.Cos(ha)
	return math.Asin(sinEl) / rad
}

// IsNight reports whether t is more than NightMargin after sunset and more
// than NightMargin before sunrise at lat/lon: the sun stays below the horizon
// for the whole window t-NightMargin .. t+NightMargin. In polar night that is
// all day; in the midnight sun it is never.
func IsNight(t time.Time, lat, lon float64) bool {
	const step = 5 * time.Minute
	for dt := -NightMargin; dt <= NightMargin; dt += step {
		if ElevationDeg(t.Add(dt), lat, lon) >= HorizonDeg {
			return false
		}
	}
	return true
}
