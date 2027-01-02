package story

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/airfield"
)

// Facts are what has happened in this mission, in mission seconds. They are
// saved, so a restarted atc.exe does not forget a radar killed before it.
type Facts struct {
	Now    float64            `json:"now"`
	Pilot  float64            `json:"pilot"` // first player in a jet; 0 = none yet
	Seen   map[string]float64 `json:"seen"`  // unit -> first seen
	Group  map[string]string  `json:"group"` // unit -> its group
	Gone   map[string]float64 `json:"gone"`  // unit -> left the mission
	Up     map[string]float64 `json:"up"`    // unit -> took off
	Down   map[string]float64 `json:"down"`  // unit -> landed after flying
	Clear  map[string]float64 `json:"clear"` // unit -> clear of the runway after landing
	FarOut map[string]bool    `json:"far"`   // unit -> has been well away from home
	Fired  map[string]float64 `json:"fired"` // unit -> let its first missile go
	Left   map[string]bool    `json:"left"`  // unit -> flew home and was taken out of the mission: not a kill
}

func newFacts() Facts {
	return Facts{Seen: map[string]float64{}, Group: map[string]string{}, Gone: map[string]float64{}, Up: map[string]float64{},
		Down: map[string]float64{}, Clear: map[string]float64{}, FarOut: map[string]bool{},
		Fired: map[string]float64{}, Left: map[string]bool{}}
}

type object struct {
	name, group, typ string
	blue             bool
	lon, lat, altFt  float64
	x, y             float64 // DCS's own map, metres east and north
	homeNm, nearNm   float64 // from home: now, and the closest it has been
	hasPos, watched  bool
	decided          bool
}

// Feed reads the Tacview stream for one mission.
type Feed struct {
	mu             sync.Mutex
	f              Facts
	objs           map[string]*object
	byName         map[string]*object
	refLon, refLat float64
	fields         []*airfield.Airfield
	home           *airfield.Airfield
	bull           *object   // blue's bullseye
	date           time.Time // the mission's date, for the magnetic variation
	players        []string
	settleAt       float64 // after a connect: when absent units count as gone
	settling       bool
	fresh          bool // no clock since the last connect
	missions       int  // goes up when a new mission begins
}

func NewFeed(theatre, home string, players []string) *Feed {
	return &Feed{f: newFacts(), objs: map[string]*object{}, byName: map[string]*object{}, fresh: true,
		fields: airfield.FieldsForMap(theatre), home: airfield.ByICAO(home), players: players}
}

func (d *Feed) isPlayer(group string) bool { return slices.Contains(d.players, group) }

// watch changes whose jets count as players, keeping what is already known: a
// story picked in mid-mission has no positions to wait for.
func (d *Feed) watch(players []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.players = players
	d.f.Pilot = 0
	for u, at := range d.f.Seen {
		if at = math.Max(at, 1); d.isPlayer(d.f.Group[u]) && (d.f.Pilot == 0 || at < d.f.Pilot) {
			d.f.Pilot = at
		}
	}
}

// Connected is a new Tacview connection: every live object is sent again.
func (d *Feed) Connected() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bull = nil
	d.objs, d.byName, d.fresh = map[string]*object{}, map[string]*object{}, true
}

const (
	settleSec = 20.0  // the whole mission has been resent by then
	flyAGLFt  = 150.0 // above the field: flying
	landAGLFt = 50.0
	deckFt    = 120.0
	fieldNm   = 3.0
	farNm     = 60.0
	firedNm   = 0.15 // a missile's first position, from the jet that fired it
	fakedNm   = 48.0 // this close to home the Ramstein mission has flown a bomber's missile for it
	turnedNm  = 3.0
	leftNm    = 100.0 // gone this far out on the way home: not shot down
)

func (d *Feed) Line(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	switch line[0] {
	case '#':
		if t, err := strconv.ParseFloat(line[1:], 64); err == nil {
			d.clock(t)
		}
		return
	case '-':
		if o := d.objs[line[1:]]; o != nil {
			delete(d.objs, line[1:])
			if o.watched && d.byName[o.name] == o {
				delete(d.byName, o.name)
				d.f.Gone[o.name] = d.f.Now
				if _, shot := d.f.Fired[o.name]; !shot && o.nearNm > 0 && o.nearNm < fakedNm {
					d.f.Fired[o.name] = d.f.Now
				}
				if o.away() && o.homeNm > leftNm {
					d.f.Left[o.name] = true
				}
			}
		}
		return
	}
	id, rest, ok := strings.Cut(line, ",")
	if !ok {
		return
	}
	if id == "0" {
		for _, p := range strings.Split(rest, ",") {
			k, v, _ := strings.Cut(p, "=")
			if k == "ReferenceTime" {
				d.date, _ = time.Parse(time.RFC3339, v)
			}
			f, err := strconv.ParseFloat(v, 64)
			if err != nil {
				continue
			}
			switch k {
			case "ReferenceLongitude":
				d.refLon = f
			case "ReferenceLatitude":
				d.refLat = f
			}
		}
		return
	}
	o := d.objs[id]
	if o == nil {
		o = &object{}
		d.objs[id] = o
	}
	if o.decided && !o.watched {
		return // infantry, missiles: thousands of them
	}
	for _, p := range strings.Split(rest, ",") {
		k, v, _ := strings.Cut(p, "=")
		switch k {
		case "Pilot":
			if i := strings.IndexByte(v, '|'); i >= 0 {
				v = v[:i]
			}
			o.name = strings.TrimSpace(v)
		case "Group":
			o.group = v
		case "Type":
			o.typ = v
		case "Color":
			o.blue = v == "Blue"
		case "T":
			o.move(strings.Split(v, "|"), d.refLon, d.refLat)
		}
	}
	if o.blue && strings.Contains(o.typ, "Bullseye") {
		d.bull = o
		return
	}
	if !o.decided && o.typ != "" && strings.Contains(o.typ, "Missile") && o.hasPos {
		o.decided = true
		if !d.fresh && !d.settling { // not the ones already flying when we connected
			d.fired(o)
		}
		return
	}
	if !o.decided && o.typ != "" && o.name != "" {
		o.decided = true
		o.watched = strings.HasPrefix(o.typ, "Air+") || strings.Contains(o.typ, "AntiAircraft")
		if o.watched {
			d.arrived(o)
		}
	}
	if o.watched && o.hasPos && !d.fresh && strings.HasPrefix(o.typ, "Air+") {
		d.moved(o)
	}
}

func (o *object) move(c []string, refLon, refLat float64) {
	get := func(i int, scale, add float64, to *float64) bool {
		if i < len(c) && c[i] != "" {
			if v, err := strconv.ParseFloat(c[i], 64); err == nil {
				*to = v*scale + add
				return true
			}
		}
		return false
	}
	a := get(0, 1, refLon, &o.lon)
	b := get(1, 1, refLat, &o.lat)
	get(2, 3.28084, 0, &o.altFt)
	o.hasPos = o.hasPos || (a && b)
	east := 3 // lon|lat|alt|east|north, or with roll|pitch|yaw in between and the heading last
	if len(c) == 9 {
		east = 6
	}
	if len(c) == 5 || len(c) == 9 {
		get(east, 1, 0, &o.x)
		get(east+1, 1, 0, &o.y)
	}
}

// away: it has turned back from home.
func (o *object) away() bool { return o.homeNm > o.nearNm+turnedNm }

// fired finds who let a missile go: it starts within 100 m of its own jet.
func (d *Feed) fired(m *object) {
	best, who := firedNm, ""
	for n, o := range d.byName {
		if nm := distNm(orb.Point{o.lon, o.lat}, orb.Point{m.lon, m.lat}); o.hasPos && nm < best && strings.HasPrefix(o.typ, "Air+") {
			best, who = nm, n
		}
	}
	if _, before := d.f.Fired[who]; who != "" && !before {
		d.f.Fired[who] = d.f.Now
	}
}

func (d *Feed) arrived(o *object) {
	d.byName[o.name] = o
	if _, was := d.f.Seen[o.name]; !was {
		d.f.Seen[o.name] = d.f.Now
	}
	if _, gone := d.f.Gone[o.name]; gone { // a player in a new jet
		delete(d.f.Gone, o.name)
		delete(d.f.Up, o.name)
		delete(d.f.Down, o.name)
		delete(d.f.Clear, o.name)
		delete(d.f.FarOut, o.name)
		delete(d.f.Fired, o.name)
		delete(d.f.Left, o.name)
	}
	d.f.Group[o.name] = o.group
	if d.isPlayer(o.group) && d.f.Pilot == 0 {
		d.f.Pilot = math.Max(d.f.Now, 1)
	}
}

func (d *Feed) clock(t float64) {
	if d.fresh {
		d.fresh = false
		if t < d.f.Now-5 { // the mission restarted
			d.reset(t)
		}
		d.settling, d.settleAt = true, t+settleSec
	} else if t < d.f.Now-5 {
		d.reset(t)
	}
	d.f.Now = t
	if d.settling && t >= d.settleAt {
		d.settling = false
		for name := range d.f.Seen {
			if _, gone := d.f.Gone[name]; !gone && d.byName[name] == nil {
				d.f.Gone[name] = t
			}
		}
	}
}

func (d *Feed) reset(t float64) {
	d.f = newFacts()
	d.f.Now = t
	d.missions++
	for _, o := range d.byName {
		d.arrived(o)
	}
}

func (d *Feed) moved(o *object) {
	pt := orb.Point{o.lon, o.lat}
	if d.home != nil {
		o.homeNm = distNm(pt, d.home.Center)
		if o.nearNm == 0 || o.homeNm < o.nearNm {
			o.nearNm = o.homeNm
		}
	}
	near, elev := fieldNm, 0.0
	atField := false
	for _, af := range d.fields {
		if nm := distNm(pt, af.Center); nm <= near {
			near, elev, atField = nm, float64(af.ElevationFt), true
		}
	}
	_, up := d.f.Up[o.name]
	flying := o.altFt > elev+flyAGLFt
	if !atField { // a carrier deck is 65-75 ft up; anything higher is in the air
		flying = o.altFt > deckFt
	}
	if flying && !up {
		d.f.Up[o.name] = d.f.Now
	}
	if !d.isPlayer(o.group) || d.home == nil {
		return
	}
	if distNm(pt, d.home.Center) >= farNm {
		d.f.FarOut[o.name] = true
	}
	_, down := d.f.Down[o.name]
	switch {
	case flying:
		delete(d.f.Down, o.name) // touch and go
		delete(d.f.Clear, o.name)
	case up && !down && o.altFt < elev+landAGLFt:
		d.f.Down[o.name] = d.f.Now
	case down:
		if _, clear := d.f.Clear[o.name]; !clear && offRunways(d.home, pt) {
			d.f.Clear[o.name] = d.f.Now
		}
	}
}

// offRunways is 50 m or more to the side of every runway.
func offRunways(af *airfield.Airfield, pt orb.Point) bool {
	cos := math.Cos(af.Center[1] * math.Pi / 180)
	xy := func(p orb.Point) (x, y float64) { return (p[0] - pt[0]) * 60 * cos, (p[1] - pt[1]) * 60 }
	for _, r := range af.RunwayPairs {
		ax, ay := xy(r.Primary.ThresholdLatLon)
		bx, by := xy(r.Reciprocal.ThresholdLatLon)
		dx, dy := bx-ax, by-ay
		l2 := dx*dx + dy*dy
		if l2 == 0 {
			continue
		}
		k := math.Max(0, math.Min(1, -(ax*dx+ay*dy)/l2))
		if math.Hypot(ax+k*dx, ay+k*dy) < 0.027 {
			return false
		}
	}
	return true
}

func distNm(a, b orb.Point) float64 {
	r := math.Pi / 180
	h := math.Pow(math.Sin((b[1]-a[1])*r/2), 2) +
		math.Cos(a[1]*r)*math.Cos(b[1]*r)*math.Pow(math.Sin((b[0]-a[0])*r/2), 2)
	return 2 * 3440.065 * math.Asin(math.Sqrt(h))
}
