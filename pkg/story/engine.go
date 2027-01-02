package story

import (
	"math"
	"sort"
	"strings"

	"github.com/paulmach/orb"
)

// LineState is how a line stands, for the launcher's tab.
type LineState struct {
	State string  `json:"state"`         // "due", "played", "skipped"; absent = waiting
	At    float64 `json:"at"`            // mission seconds
	Why   string  `json:"why,omitempty"` // for skipped
}

// Saved is everything needed to carry on after an atc.exe restart.
type Saved struct {
	Story    string               `json:"story"`
	Session  int64                `json:"session"` // the launcher's Start press
	Started  float64              `json:"started"` // mission seconds; <0 = not yet
	Lines    map[string]LineState `json:"lines"`
	Due      map[string]float64   `json:"due"`
	Who      map[string]string    `json:"who"` // the player who set a line off
	LastAir  float64              `json:"lastAir"`
	Facts    Facts                `json:"facts"`
	Missions int                  `json:"-"`
}

// Engine decides which line is due on one station's frequency.
type Engine struct {
	S       *Story
	Feed    *Feed
	Station string
	V       Saved
	run     bool
}

func NewEngine(s *Story, station string) *Engine {
	e := &Engine{S: s, Feed: NewFeed(s.Theatre, s.Home, s.Players), Station: station}
	e.rewind()
	return e
}

// Follow takes over old's feed, so a story picked mid-mission knows at once
// what is in it, other player groups included. False when it is another home's.
func (e *Engine) Follow(old *Engine) bool {
	if e.S.Theatre != old.S.Theatre || e.S.Home != old.S.Home {
		return false
	}
	e.Feed, e.V.Missions = old.Feed, old.V.Missions
	e.Feed.watch(e.S.Players)
	return true
}

func (e *Engine) rewind() {
	e.V.Story, e.V.Started, e.V.LastAir = e.S.ID, -1, 0
	e.V.Lines, e.V.Due, e.V.Who = map[string]LineState{}, map[string]float64{}, map[string]string{}
}

// Restore carries on from a saved state of the same story.
func (e *Engine) Restore(v Saved) {
	if v.Story != e.S.ID || v.Lines == nil || v.Due == nil || v.Who == nil || v.Facts.Seen == nil || v.Facts.Group == nil ||
		v.Facts.Gone == nil || v.Facts.Up == nil || v.Facts.Down == nil || v.Facts.Clear == nil || v.Facts.FarOut == nil {
		return
	}
	e.Feed.mu.Lock()
	defer e.Feed.mu.Unlock()
	if v.Facts.Fired == nil { // saved by an older version
		v.Facts.Fired = map[string]float64{}
	}
	if v.Facts.Left == nil {
		v.Facts.Left = map[string]bool{}
	}
	e.Feed.f = v.Facts
	v.Facts = Facts{}
	e.V = v
}

// Control applies the launcher's Start/Stop. A new session starts over.
func (e *Engine) Control(run bool, session int64) {
	if session != e.V.Session {
		e.rewind()
		e.V.Session = session
	}
	e.run = run
}

func (e *Engine) Running() bool { return e.run }

// Snapshot is the state to save, facts included.
func (e *Engine) Snapshot() Saved {
	e.Feed.mu.Lock()
	defer e.Feed.mu.Unlock()
	v := e.V
	v.Facts = e.Feed.f
	return v
}

const (
	goneSec  = 5.0  // a kill counts once the mission has run on this long: it did not just end
	mateSec  = 10.0 // a wingman still there this long after: shot down, not sent home
	orderGap = 1.0
)

// Next is the line to say now, nil for none. Call it about once a second.
func (e *Engine) Next() *Line {
	d := e.Feed
	d.mu.Lock()
	defer d.mu.Unlock()
	if e.V.Missions != d.missions {
		session := e.V.Session
		e.rewind() // the mission restarted: the story does too
		e.V.Session, e.V.Missions = session, d.missions
	}
	if !e.run || d.fresh || d.settling {
		return nil
	}
	if !e.proven() {
		return nil
	}
	now := d.f.Now
	if e.V.Started < 0 {
		e.V.Started = now
	}
	if len(e.playersIn()) == 0 {
		return nil
	}
	var due []*Line
	for _, l := range e.S.Lines {
		if l.Station != e.Station {
			continue
		}
		st := e.V.Lines[l.ID]
		if st.State == "played" && l.repeat > 0 {
			if at := st.At + l.repeat; at <= now && e.unfit(l) == "" {
				e.V.Due[l.ID] = at
				due = append(due, l)
			}
			continue
		}
		if st.State == "played" || st.State == "skipped" {
			continue
		}
		at, latched := e.V.Due[l.ID]
		if !latched {
			var ok bool
			if at, ok = e.dueAt(l); !ok || at > now {
				continue
			}
			if l.up != "" && !e.airborne(l.up) && now-at <= l.late {
				continue // its time still runs from the trigger
			}
			if l.trig.kind != "spare" {
				e.V.Due[l.ID] = at
			}
		}
		if why := e.unfit(l); why != "" {
			e.V.Lines[l.ID] = LineState{"skipped", now, why}
			continue
		}
		if now-at > l.late && l.trig.kind != "spare" {
			e.V.Lines[l.ID] = LineState{"skipped", now, "too late"}
			continue
		}
		if l.trig.kind != "spare" {
			e.V.Lines[l.ID] = LineState{State: "due", At: at}
		}
		due = append(due, l)
	}
	if len(due) == 0 {
		return nil
	}
	// The line that runs out first goes first; a spare only when nothing else is due.
	left := func(l *Line) float64 {
		if l.trig.kind == "spare" {
			return 1e9
		}
		return e.V.Due[l.ID] + l.late
	}
	sort.SliceStable(due, func(i, j int) bool { return left(due[i]) < left(due[j])-orderGap })
	return due[0]
}

func (e *Engine) proven() bool {
	_, ok := e.Feed.f.Seen[e.S.Proof]
	return ok || e.S.Proof == ""
}

// WrongMission: the feed has settled and the story's proof unit never appeared.
func (e *Engine) WrongMission() bool {
	e.Feed.mu.Lock()
	defer e.Feed.mu.Unlock()
	return !e.Feed.fresh && !e.Feed.settling && !e.proven()
}

// StillFits is asked again just before a line goes on the air.
func (e *Engine) StillFits(l *Line) bool {
	e.Feed.mu.Lock()
	defer e.Feed.mu.Unlock()
	return e.unfit(l) == ""
}

// unfit is why a line would no longer be true, "" when it is fine.
func (e *Engine) unfit(l *Line) string {
	if l.unlessSet != "" && e.deadIn(l.unlessSet) >= l.unlessMin {
		return "no longer true"
	}
	if l.firedSet != "" {
		if n := e.firedIn(l.firedSet); n < l.firedLo || n > l.firedHi {
			return "not how it went"
		}
	}
	for _, y := range l.Says {
		for _, m := range liveRe.FindAllStringSubmatch(y.Text, -1) {
			if e.lead(m[2]) == nil || e.Feed.bull == nil {
				return "nothing left to point at"
			}
		}
	}
	if l.before != "" {
		for u := range e.Feed.f.Seen {
			if e.Feed.f.Group[u] == l.before {
				return "overtaken by events"
			}
		}
	}
	if l.up != "" && !e.airborne(l.up) {
		return l.up + " is not airborne"
	}
	if l.trig.kind == "pilot" { // started with a player already flying: the ramp talk is over
		for u, at := range e.Feed.f.Up {
			if e.Feed.isPlayer(e.Feed.f.Group[u]) && at <= e.V.Started {
				return "already airborne"
			}
		}
	}
	if l.trig.kind == "dead" || l.trig.kind == "return" {
		if n := e.deadIn(l.trig.arg); n < l.trig.lo || n > l.trig.hi {
			return "overtaken by events"
		}
	}
	return ""
}

// Played marks a line said, whoever asked for it.
func (e *Engine) Played(id string) {
	e.Feed.mu.Lock()
	defer e.Feed.mu.Unlock()
	e.V.Lines[id] = LineState{State: "played", At: e.Feed.f.Now}
	e.V.LastAir = e.Feed.f.Now
}

// Text fills in the player the line is about.
func (e *Engine) Text(l *Line, text string) string {
	if !strings.Contains(text, "{") {
		return text
	}
	e.Feed.mu.Lock()
	defer e.Feed.mu.Unlock()
	text = liveRe.ReplaceAllStringFunc(text, func(tag string) string {
		m := liveRe.FindStringSubmatch(tag)
		o := e.lead(m[2])
		if o == nil || e.Feed.bull == nil {
			return "position unknown" // only if it went this very second
		}
		if m[1] == "miles" {
			return spokenNumber(int(math.Round(o.homeNm)))
		}
		return e.Feed.where(o)
	})
	who := e.V.Who[l.ID]
	if who == "" {
		if in := e.playersIn(); len(in) > 0 {
			who = in[0]
		}
	}
	return strings.ReplaceAll(text, "{raider}", SpokenPlayer(who))
}

// SpokenPlayer is "Raider 302" as said: "Raider three zero two".
func SpokenPlayer(name string) string {
	if name == "" {
		return "Raider flight"
	}
	words := [...]string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "niner"}
	var b strings.Builder
	for _, r := range name {
		if r >= '0' && r <= '9' {
			b.WriteString(" " + words[r-'0'] + " ")
		} else if r == '-' {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func (e *Engine) playersIn() []string {
	var out []string
	for n, o := range e.Feed.byName {
		if e.Feed.isPlayer(o.group) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func (e *Engine) airborne(unit string) bool {
	_, up := e.Feed.f.Up[unit]
	_, gone := e.Feed.f.Gone[unit]
	_, down := e.Feed.f.Down[unit]
	return up && !gone && !down
}

func (e *Engine) deadIn(set string) int {
	n := 0
	for _, u := range e.S.sets[set] {
		if at, gone := e.Feed.f.Gone[u]; gone && !e.Feed.f.Left[u] && e.Feed.f.Now-at >= goneSec {
			n++
		}
	}
	return n
}

// dueAt is when the line's moment came, false while it has not.
func (e *Engine) dueAt(l *Line) (float64, bool) {
	f, t := &e.Feed.f, l.trig
	if l.needs != "" && e.V.Lines[l.needs].State != "played" {
		return 0, false
	}
	inGroup := func(unit string) bool {
		if t.arg == "players" {
			return e.Feed.isPlayer(f.Group[unit])
		}
		return strings.HasPrefix(f.Group[unit]+" ", t.arg+" ") || f.Group[unit] == t.arg
	}
	first := func(m map[string]float64) (float64, bool) {
		best, ok := 0.0, false
		for u, at := range m {
			if inGroup(u) && (!ok || at < best) {
				best, ok = at, true
			}
		}
		return best + t.delay, ok
	}
	switch t.kind {
	case "pilot":
		return max(f.Pilot, e.V.Started) + t.delay, f.Pilot > 0
	case "clock": // the mission's own clock, whenever the story was started
		return f.Pilot + t.delay, f.Pilot > 0
	case "airborne":
		return first(f.Up)
	case "appears":
		return first(f.Seen)
	case "after":
		st := e.V.Lines[t.arg]
		return st.At + t.delay, st.State == "played"
	case "spare":
		since := max(e.V.LastAir, e.V.Started)
		return since + t.delay, f.Pilot > 0
	case "dead":
		var at []float64
		for _, u := range e.S.sets[t.arg] {
			if g, gone := f.Gone[u]; gone && !f.Left[u] {
				at = append(at, g)
			}
		}
		if len(at) < t.lo || t.lo == 0 {
			return 0, false
		}
		sort.Float64s(at)
		return at[t.lo-1] + goneSec + t.delay, true
	case "fires":
		best, ok := 0.0, false
		for _, u := range e.S.sets[t.arg] {
			at, shot := f.Fired[u]
			if gone, isGone := f.Gone[u]; isGone && gone == at {
				continue // no missile was seen, only counted when the jet went down
			}
			if shot && (!ok || at < best) {
				best, ok = at, true
			}
		}
		return best + t.delay, ok
	case "inbound":
		o := e.lead(t.arg)
		return f.Now, o != nil && o.hasPos && o.homeNm > 0 && o.homeNm <= t.nm
	case "clear": // none of them can fire any more
		last, seen := 0.0, false
		for _, u := range e.S.sets[t.arg] {
			if _, in := f.Seen[u]; !in {
				continue
			}
			seen = true
			gone, isGone := f.Gone[u]
			if isGone {
				gone += goneSec
			}
			shot, hasShot := f.Fired[u]
			switch {
			case hasShot:
				last = max(last, shot)
			case isGone:
				last = max(last, gone)
			case e.hasFired(u): // turned for home without our seeing a missile
				last = f.Now - t.delay
			default:
				return 0, false
			}
		}
		return last + t.delay, seen
	case "lost":
		for u, at := range f.Gone {
			if !inGroup(u) || f.Now-at < mateSec {
				continue
			}
			for v := range f.Seen {
				if g, gone := f.Gone[v]; v != u && f.Group[v] == f.Group[u] && (!gone || g > at+mateSec) {
					return at + mateSec + t.delay, true
				}
			}
		}
	case "near", "return":
		for _, p := range e.playersIn() {
			o := e.Feed.byName[p]
			if _, up := f.Up[p]; !up || !o.hasPos {
				continue
			}
			to := e.S.points[t.arg]
			if t.kind == "return" {
				if !f.FarOut[p] || e.Feed.home == nil {
					continue
				}
				to = e.Feed.home.Center
			}
			if distNm(orb.Point{o.lon, o.lat}, to) <= t.nm {
				if t.kind == "return" && (e.deadIn(t.arg) < t.lo || e.deadIn(t.arg) > t.hi) {
					return 0, false
				}
				e.V.Who[l.ID] = p
				return f.Now, true
			}
		}
	case "landed":
		for _, p := range e.playersIn() {
			if at, ok := f.Clear[p]; ok && f.FarOut[p] && at+t.delay <= f.Now {
				e.V.Who[l.ID] = p
				return at + t.delay, true
			}
		}
	}
	return 0, false
}
