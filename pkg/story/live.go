package story

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/gci/bearings"
)

// Live positions in a line (Ramstein Raid 2027-01-01, operator: "command and
// darkstar give us BE for Raid"): {where SET} is the set's lead jet from blue's
// bullseye, {miles SET} its distance from home.
var liveRe = regexp.MustCompile(`\{(where|miles) ([^{} ]+)\}`)

// launchedNm: a bomber that came this close to home and turned back has fired.
// The Ramstein mission flies the missile itself when the jet will not.
const launchedNm = 58.0

// lead is the live jet of a set closest to home that still has its missile.
func (e *Engine) lead(set string) *object {
	var best *object
	for _, u := range e.S.sets[set] {
		if o := e.Feed.byName[u]; o != nil && o.hasPos && !e.hasFired(u) && (best == nil || o.homeNm < best.homeNm) {
			best = o
		}
	}
	return best
}

func (e *Engine) hasFired(unit string) bool {
	if _, ok := e.Feed.f.Fired[unit]; ok {
		return true
	}
	o := e.Feed.byName[unit]
	return e.Feed.f.Left[unit] || (o != nil && o.away() && o.nearNm < launchedNm)
}

func (e *Engine) firedIn(set string) int {
	n := 0
	for _, u := range e.S.sets[set] {
		if e.hasFired(u) {
			n++
		}
	}
	return n
}

// where reads "bullseye zero eight one, eighty six, thirty two thousand, hot".
// The jet's bullseye is off DCS's map grid less the magnetic variation, not off
// true north: in Germany the two are 9 degrees apart. Tacview sends the map's
// own east and north, so no projection is needed.
func (d *Feed) where(o *object) string {
	dx, dy := o.x-d.bull.x, o.y-d.bull.y
	variation := 0.0
	date := d.date
	if date.IsZero() {
		date = time.Date(2005, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if v, err := bearings.Declination(orb.Point{d.bull.lon, d.bull.lat}, date); err == nil {
		variation = v.Degrees()
	}
	brg := int(math.Round(math.Mod(math.Atan2(dx, dy)*180/math.Pi-variation+720, 360)))
	if brg == 0 {
		brg = 360
	}
	words := [...]string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "niner"}
	digits := make([]string, 0, 3)
	for _, r := range fmt.Sprintf("%03d", brg) {
		digits = append(digits, words[r-'0'])
	}
	aspect := "hot"
	if o.away() {
		aspect = "cold"
	}
	return fmt.Sprintf("bullseye %s, %s, %s thousand, %s", strings.Join(digits, " "),
		spokenNumber(int(math.Round(math.Hypot(dx, dy)/1852))), spokenNumber(max(1, int(math.Round(o.altFt/1000)))), aspect)
}

// spokenNumber is 0 to 999 in words, the way a distance is said.
func spokenNumber(n int) string {
	small := [...]string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve",
		"thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"}
	tens := [...]string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}
	switch {
	case n < 0 || n > 999:
		return fmt.Sprint(n)
	case n < 20:
		return small[n]
	case n < 100 && n%10 == 0:
		return tens[n/10]
	case n < 100:
		return tens[n/10] + " " + small[n%10]
	case n%100 == 0:
		return small[n/100] + " hundred"
	}
	return small[n/100] + " hundred " + spokenNumber(n%100)
}
