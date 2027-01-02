// Package story is mission radio traffic: a story file of lines, each set off
// by something that happens in the mission (operator 2026-12-30, Germany:
// "more scenario/mission based Tower and Command traffic"). parse.go reads the
// file, feed.go learns what happened from Tacview, engine.go decides what is
// due. cmd/atc/radio_story.go puts it on the air; the launcher's Radio Story
// tab starts and stops it.
package story

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/paulmach/orb"
)

// Say is one transmission.
type Say struct {
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
}

// Line is one exchange and what sets it off.
type Line struct {
	ID      string `json:"id"`
	Part    string `json:"part"`
	Station string `json:"station"` // "command", "tower" or "radar"
	When    string `json:"when"`
	Says    []Say  `json:"says"`

	trig      trigger
	late      float64 // seconds after which it is dropped
	unlessSet string
	unlessMin int
	needs     string
	repeat    float64 // said again this often while it stays true
	firedSet  string  // only while this many of the set have fired
	firedLo   int
	firedHi   int
	before    string // dropped once this group is in the mission
	up        string // held until this unit is airborne, dropped if it is lost
}

type trigger struct {
	kind   string
	arg    string // group, set, point or line id
	nm     float64
	lo, hi int
	delay  float64
}

// Story is one parsed file.
type Story struct {
	ID      string   `json:"id"` // file name without .txt
	Title   string   `json:"title"`
	Theatre string   `json:"theatre"`
	Mission string   `json:"mission"` // part of the .miz name
	Command string   `json:"command"`
	Tower   string   `json:"tower"`
	Radar   string   `json:"radar"` // the AWACS, "" = it has no lines
	Home    string   `json:"home"`  // ICAO whose tower speaks
	Players []string `json:"-"`     // the player groups
	// Hidden: the launcher shows a line only once it has played, so pilots do not
	// read the mission in advance.
	Hidden bool   `json:"hidden"`
	Not    string `json:"-"` // a mission name that is not this one
	Proof  string `json:"-"` // a unit the right mission has
	// Replaces is the id of an older story this one takes the place of; Dir
	// leaves that one out.
	Replaces string            `json:"-"`
	Voices   map[string]string `json:"-"`
	Lines    []*Line           `json:"lines"`

	sets   map[string][]string
	points map[string]orb.Point
}

const defaultLate = 180

// Dir lists the current stories in dir, good ones only; bad files come back as
// errors. Retired stories live in the "old" folder, which is not read.
func Dir(dir string) (out []*Story, errs []error) {
	files, _ := filepath.Glob(filepath.Join(dir, "*.txt"))
	sort.Strings(files)
	for _, f := range files {
		s, err := Load(f)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(f), err))
			continue
		}
		out = append(out, s)
	}
	replaced := map[string]bool{}
	for _, s := range out {
		replaced[s.Replaces] = true
	}
	return slices.DeleteFunc(out, func(s *Story) bool { return replaced[s.ID] }), errs
}

func Load(path string) (*Story, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s, err := Parse(string(b))
	if err != nil {
		return nil, err
	}
	s.ID = strings.TrimSuffix(filepath.Base(path), ".txt")
	return s, nil
}

func Parse(text string) (*Story, error) {
	s := &Story{Voices: map[string]string{}, sets: map[string][]string{}, points: map[string]orb.Point{}}
	var cur *Line
	ids := map[string]bool{}
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\ufeff")
	for i, raw := range strings.Split(text, "\n") {
		l := strings.TrimSpace(raw)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		bad := func(f string, a ...any) error { return fmt.Errorf("line %d: %s", i+1, fmt.Sprintf(f, a...)) }
		if strings.HasPrefix(l, "==") {
			f := strings.Split(strings.TrimSpace(strings.TrimPrefix(l, "==")), "|")
			if len(f) < 4 {
				return nil, bad("want == id | part | station | when")
			}
			for j := range f {
				f[j] = strings.TrimSpace(f[j])
			}
			cur = &Line{ID: f[0], Part: f[1], Station: strings.ToLower(f[2]), When: f[3], late: defaultLate}
			if cur.ID == "" || ids[cur.ID] {
				return nil, bad("line id %q is empty or used twice", cur.ID)
			}
			ids[cur.ID] = true
			if cur.Station != "command" && cur.Station != "tower" && cur.Station != "radar" {
				return nil, bad("station must be command, tower or radar, not %q", f[2])
			}
			var err error
			if cur.trig, err = parseTrigger(f[3]); err != nil {
				return nil, bad("%v", err)
			}
			for _, o := range f[4:] {
				if err := cur.option(o); err != nil {
					return nil, bad("%v", err)
				}
			}
			s.Lines = append(s.Lines, cur)
			continue
		}
		key, val, ok := strings.Cut(l, ":")
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		if !ok || val == "" {
			return nil, bad("want name: text")
		}
		if cur != nil {
			cur.Says = append(cur.Says, Say{key, val})
			continue
		}
		switch word, rest, _ := strings.Cut(key, " "); word {
		case "not":
			s.Not = val
		case "proof":
			s.Proof = val
		case "replaces":
			s.Replaces = val
		case "title":
			s.Title = val
		case "theatre":
			s.Theatre = strings.ToLower(val)
		case "mission":
			s.Mission = val
		case "players":
			for _, n := range strings.Split(val, ",") {
				if n = strings.TrimSpace(n); n != "" {
					s.Players = append(s.Players, n)
				}
			}
		case "hidden":
			s.Hidden = strings.EqualFold(val, "yes")
		case "home":
			s.Home = strings.ToUpper(val)
		case "command":
			s.Command = val
		case "tower":
			s.Tower = val
		case "radar":
			s.Radar = val
		case "set":
			for _, n := range strings.Split(val, ",") {
				s.sets[rest] = append(s.sets[rest], strings.TrimSpace(n))
			}
		case "point":
			var lat, lon float64
			if _, err := fmt.Sscan(val, &lat, &lon); err != nil {
				return nil, bad("point wants latitude longitude")
			}
			s.points[rest] = orb.Point{lon, lat}
		case "voice":
			s.Voices[rest] = strings.ToLower(val)
		default:
			return nil, bad("unknown setting %q", key)
		}
	}
	return s, s.check(ids)
}

// check catches a story that would load and then stay silent.
func (s *Story) check(ids map[string]bool) error {
	if s.Title == "" || s.Theatre == "" || s.Mission == "" || len(s.Players) == 0 || s.Command == "" || len(s.Lines) == 0 {
		return fmt.Errorf("title, theatre, mission, players, command and at least one line are needed")
	}
	for _, l := range s.Lines {
		if len(l.Says) == 0 {
			return fmt.Errorf("line %s says nothing", l.ID)
		}
		for _, y := range l.Says {
			if s.Voices[y.Speaker] == "" && y.Speaker != s.Own(l) {
				return fmt.Errorf("line %s: no voice for %q", l.ID, y.Speaker)
			}
			for _, m := range liveRe.FindAllStringSubmatch(y.Text, -1) {
				if len(s.sets[m[2]]) == 0 {
					return fmt.Errorf("line %s: no set %q", l.ID, m[2])
				}
			}
			if rest := liveRe.ReplaceAllString(strings.ReplaceAll(y.Text, "{raider}", ""), ""); strings.ContainsAny(rest, "{}") {
				return fmt.Errorf("line %s: cannot read the { } in it", l.ID)
			}
		}
		t := l.trig
		if (t.kind == "after" && !ids[t.arg]) || (l.needs != "" && !ids[l.needs]) {
			return fmt.Errorf("line %s follows a line that does not exist", l.ID)
		}
		if n := len(s.sets[t.arg]); (t.kind == "dead" || t.kind == "return") && (n == 0 || t.hi > n) {
			return fmt.Errorf("line %s: set %q is missing or too small", l.ID, t.arg)
		}
		if (t.kind == "fires" || t.kind == "clear" || t.kind == "inbound") && len(s.sets[t.arg]) == 0 {
			return fmt.Errorf("line %s: no set %q", l.ID, t.arg)
		}
		if l.firedSet != "" && len(s.sets[l.firedSet]) == 0 {
			return fmt.Errorf("line %s: no set %q", l.ID, l.firedSet)
		}
		if l.Station == "radar" && s.Radar == "" {
			return fmt.Errorf("line %s needs a radar: name at the top", l.ID)
		}
		if l.unlessSet != "" && len(s.sets[l.unlessSet]) < l.unlessMin {
			return fmt.Errorf("line %s: set %q is missing or too small", l.ID, l.unlessSet)
		}
		if _, ok := s.points[t.arg]; t.kind == "near" && !ok {
			return fmt.Errorf("line %s: no point %q", l.ID, t.arg)
		}
	}
	return nil
}

// Fits reports whether a mission file name is this story's mission.
func (s *Story) Fits(miz string) bool {
	miz = strings.ToUpper(miz)
	return strings.Contains(miz, strings.ToUpper(s.Mission)) && (s.Not == "" || !strings.Contains(miz, strings.ToUpper(s.Not)))
}

// Own is the station SkyEye itself speaks as on the line's frequency.
func (s *Story) Own(l *Line) string {
	if l.Station == "tower" {
		return s.Tower
	}
	if l.Station == "radar" {
		return s.Radar
	}
	return s.Command
}

func (l *Line) option(o string) error {
	f := strings.Fields(o)
	switch {
	case len(f) == 2 && f[0] == "late":
		d, err := parseClock(f[1])
		l.late = d
		return err
	case len(f) == 3 && f[0] == "unless":
		n, err := strconv.Atoi(f[2])
		l.unlessSet, l.unlessMin = f[1], n
		return err
	case len(f) == 2 && f[0] == "repeat":
		d, err := parseClock(f[1])
		l.repeat = d
		return err
	case len(f) == 3 && f[0] == "fired":
		lo, hi, ranged := strings.Cut(f[2], "-")
		n, err := strconv.Atoi(lo)
		l.firedSet, l.firedLo, l.firedHi = f[1], n, n
		if ranged && err == nil {
			l.firedHi, err = strconv.Atoi(hi)
		}
		return err
	case len(f) == 2 && f[0] == "needs":
		l.needs = f[1]
		return nil
	}
	if len(f) > 1 && f[0] == "before" {
		l.before = strings.Join(f[1:], " ")
		return nil
	}
	if len(f) > 1 && f[0] == "up" {
		l.up = strings.Join(f[1:], " ")
		return nil
	}
	return fmt.Errorf("unknown option %q", o)
}

func parseClock(s string) (float64, error) {
	m, sec, ok := strings.Cut(s, ":")
	a, e1 := strconv.Atoi(m)
	b, e2 := strconv.Atoi(sec)
	if !ok || e1 != nil || e2 != nil || a < 0 || b < 0 || b > 59 {
		return 0, fmt.Errorf("time %q is not m:ss", s)
	}
	return float64(a*60 + b), nil
}

func parseTrigger(w string) (t trigger, err error) {
	f := strings.Fields(w)
	if n := len(f); n > 1 && strings.HasPrefix(f[n-1], "+") {
		if t.delay, err = parseClock(f[n-1][1:]); err != nil {
			return t, err
		}
		f = f[:n-1]
	}
	if len(f) == 0 {
		return t, fmt.Errorf("no trigger")
	}
	t.kind, f = f[0], f[1:]
	num := func(s string) float64 {
		v, e := strconv.ParseFloat(s, 64)
		if e != nil || v < 0 {
			err = fmt.Errorf("%q is not a number", s)
		}
		return v
	}
	n := map[string]int{"pilot": 0, "clock": 0, "landed": 0, "spare": 0, "after": 1, "near": 2, "dead": 2, "return": 3, "fires": 1, "clear": 1, "inbound": 2}
	want, known := n[t.kind]
	switch {
	case t.kind == "airborne" || t.kind == "appears" || t.kind == "lost":
		if len(f) == 0 {
			return t, fmt.Errorf("%s needs a group", t.kind)
		}
		t.arg = strings.Join(f, " ")
	case !known || len(f) != want:
		return t, fmt.Errorf("cannot read trigger %q", w)
	case t.kind == "after" || t.kind == "fires" || t.kind == "clear":
		t.arg = f[0]
	case t.kind == "near" || t.kind == "inbound":
		t.arg, t.nm = f[0], num(f[1])
	case t.kind == "dead":
		t.arg, t.lo = f[0], int(num(f[1]))
		t.hi = t.lo
	case t.kind == "return":
		lo, hi, ranged := strings.Cut(f[2], "-")
		t.nm, t.arg, t.lo = num(f[0]), f[1], int(num(lo))
		if t.hi = t.lo; ranged {
			t.hi = int(num(hi))
		}
	}
	return t, err
}
