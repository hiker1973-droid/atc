package miz

import (
	"archive/zip"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"sort"
	"strings"
)

// Plan is a mission as a briefing needs it: the Briefing plus player seats,
// routes, carriers and every opposing group. It names every enemy unit, hidden
// ones included, so a caller must not pass Enemies on to pilots unfiltered.
type Plan struct {
	Info    Briefing
	Side    string // the players' coalition: "blue" or "red"
	Flights []PlanFlight
	Enemies []PlanEnemy
	Ships   []PlanShip // the players' side ships with TACAN/ICLS or a deck
}

// PlanFlight is one group with player seats.
type PlanFlight struct {
	Name     string
	Aircraft string
	Task     string
	FreqMHz  float64
	FuelKg   float64 // internal fuel of the first seat
	Seats    []PlanSeat
	Route    []PlanPoint
}

// PlanSeat is one player slot.
type PlanSeat struct {
	Callsign string // e.g. "Enfield11"
	Tail     string // the slot's onboard number
}

// PlanPoint is a waypoint. BearingT and DistNm are from the point before it.
type PlanPoint struct {
	Name     string
	AltFt    float64
	X, Y     float64 // DCS map metres: x north, y east
	BearingT float64
	DistNm   float64
}

// PlanEnemy is one opposing group.
type PlanEnemy struct {
	Group    string
	Category string // "air", "ground", "ship"
	Types    string // "2 x MiG-29A"
	Hidden   bool   // hidden in the mission, or late activated
	X, Y     float64
	BullDeg  float64 // true bearing from the players' bullseye
	BullNm   float64
}

// PlanShip is a ship pilots may need.
type PlanShip struct {
	Name  string
	Type  string
	TACAN string // "72X STN"
	ICLS  string
}

const (
	metresPerNm = 1852.0
	feetPerM    = 3.28084
)

// bearingDist is the true bearing and distance from a to b on the DCS grid.
func bearingDist(ax, ay, bx, by float64) (deg, nm float64) {
	dx, dy := bx-ax, by-ay
	deg = math.Mod(math.Atan2(dy, dx)*180/math.Pi+360, 360)
	return deg, math.Hypot(dx, dy) / metresPerNm
}

// ReadPlan reads a .miz for the briefing page.
func ReadPlan(mizPath string) (*Plan, error) {
	info, err := ReadBriefing(mizPath)
	if err != nil {
		return nil, err
	}
	zr, err := zip.OpenReader(mizPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	read := func(name string) string {
		for _, f := range zr.File {
			if f.Name == name {
				rc, err := f.Open()
				if err != nil {
					return ""
				}
				defer rc.Close()
				b, _ := io.ReadAll(rc)
				return string(b)
			}
		}
		return ""
	}
	m, err := parseLuaTable(read("mission"))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", filepath.Base(mizPath), err)
	}
	dict := map[string]any{}
	if d := read("l10n/DEFAULT/dictionary"); d != "" {
		if t, err := parseLuaTable(d); err == nil {
			dict = t
		}
	}
	text := func(g map[string]any, k string) string {
		v := strOf(g, k)
		if strings.HasPrefix(v, "DictKey_") {
			v, _ = dict[v].(string)
		}
		return strings.TrimSpace(v)
	}

	p := &Plan{Info: *info, Side: "blue"}
	seats := map[string]int{}
	for _, f := range info.Flights {
		seats[f.Coalition] += f.Slots
	}
	if seats["red"] > seats["blue"] {
		p.Side = "red"
	}
	enemy := map[string]string{"blue": "red", "red": "blue"}[p.Side]

	groups := func(side, kind string, fn func(g map[string]any, units []map[string]any)) {
		for _, c := range items(tbl(m, "coalition", side, "country")) {
			for _, g := range items(tbl(c, kind, "group")) {
				gm, _ := g.(map[string]any)
				var units []map[string]any
				for _, u := range items(tbl(gm, "units")) {
					if um, ok := u.(map[string]any); ok {
						units = append(units, um)
					}
				}
				if len(units) > 0 {
					fn(gm, units)
				}
			}
		}
	}

	bull := tbl(m, "coalition", p.Side, "bullseye")
	bx, by := numOf(bull, "x"), numOf(bull, "y")

	for _, kind := range []string{"plane", "helicopter"} {
		groups(p.Side, kind, func(g map[string]any, units []map[string]any) {
			f := PlanFlight{Name: text(g, "name"), Task: strOf(g, "task"), FreqMHz: numOf(g, "frequency")}
			for _, u := range units {
				if sk := strOf(u, "skill"); sk != "Client" && sk != "Player" {
					continue
				}
				if len(f.Seats) == 0 {
					f.Aircraft = strOf(u, "type")
					f.FuelKg = numOf(tbl(u, "payload"), "fuel")
				}
				cs := strOf(u, "callsign")
				if t := tbl(u, "callsign"); t != nil {
					cs = strOf(t, "name")
				}
				f.Seats = append(f.Seats, PlanSeat{Callsign: cs, Tail: strOf(u, "onboard_num")})
			}
			if len(f.Seats) == 0 {
				return
			}
			var px, py float64
			for i, w := range items(tbl(g, "route", "points")) {
				wm, _ := w.(map[string]any)
				pt := PlanPoint{Name: text(wm, "name"), AltFt: numOf(wm, "alt") * feetPerM, X: numOf(wm, "x"), Y: numOf(wm, "y")}
				if i > 0 {
					pt.BearingT, pt.DistNm = bearingDist(px, py, pt.X, pt.Y)
				}
				px, py = pt.X, pt.Y
				f.Route = append(f.Route, pt)
			}
			p.Flights = append(p.Flights, f)
		})
	}

	for kind, category := range map[string]string{"plane": "air", "helicopter": "air", "vehicle": "ground", "ship": "ship"} {
		groups(enemy, kind, func(g map[string]any, units []map[string]any) {
			count := map[string]int{}
			var order []string
			for _, u := range units {
				t := strOf(u, "type")
				if count[t] == 0 {
					order = append(order, t)
				}
				count[t]++
			}
			var types []string
			for _, t := range order {
				types = append(types, fmt.Sprintf("%d x %s", count[t], t))
			}
			e := PlanEnemy{Group: text(g, "name"), Category: category, Types: strings.Join(types, ", "),
				X: numOf(units[0], "x"), Y: numOf(units[0], "y")}
			for _, k := range []string{"hidden", "hiddenOnPlanner", "hiddenOnMFD", "lateActivation"} {
				if b, _ := g[k].(bool); b {
					e.Hidden = true
				}
			}
			e.BullDeg, e.BullNm = bearingDist(bx, by, e.X, e.Y)
			p.Enemies = append(p.Enemies, e)
		})
	}
	sort.Slice(p.Enemies, func(i, j int) bool {
		a, b := p.Enemies[i], p.Enemies[j]
		if a.Category != b.Category {
			return a.Category < b.Category
		}
		return a.Group < b.Group
	})

	groups(p.Side, "ship", func(g map[string]any, units []map[string]any) {
		tacan, icls := beacons(g)
		for i, u := range units {
			t := strOf(u, "type")
			deck := strings.Contains(t, "CVN") || strings.HasPrefix(t, "LHA") || strings.Contains(t, "Stennis") || strings.Contains(t, "Forrestal") || strings.Contains(t, "KUZNECOW")
			if !deck && !(i == 0 && tacan+icls != "") {
				continue
			}
			s := PlanShip{Name: text(u, "name"), Type: t}
			if i == 0 {
				s.TACAN, s.ICLS = tacan, icls
			}
			p.Ships = append(p.Ships, s)
		}
	})
	return p, nil
}

// beacons finds a group's TACAN and ICLS in its waypoint actions.
func beacons(g map[string]any) (tacan, icls string) {
	for _, w := range items(tbl(g, "route", "points")) {
		for _, t := range items(tbl(w, "task", "params", "tasks")) {
			a := tbl(t, "params", "action")
			par := tbl(a, "params")
			switch strOf(a, "id") {
			case "ActivateBeacon":
				tacan = strings.TrimSpace(strOf(par, "channel") + strOf(par, "modeChannel") + " " + strOf(par, "callsign"))
			case "ActivateICLS":
				icls = strOf(par, "channel")
			}
		}
	}
	return tacan, icls
}
