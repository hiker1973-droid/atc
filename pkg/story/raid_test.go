package story

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/paulmach/orb"

	"github.com/vsfg7/atc/pkg/gci/encyclopedia/terrains"
)

// The Ramstein Raid mission's own numbers, metres east and north on DCS's map.
var (
	raidBull = orb.Point{-744793, -392221}
	raidHome = orb.Point{-934700.9, -498159.2}
)

type raid struct {
	*world
	pos  map[string]orb.Point
	lost map[string]bool
	back map[string]bool
	text []string
}

func germanMap(t *testing.T) func(orb.Point) orb.Point {
	for _, m := range terrains.All {
		if m.Name == terrains.ColdWarGermany {
			return m.Projection().ToWGS84
		}
	}
	t.Fatal("no Germany")
	return nil
}

func newRaid(t *testing.T, station string) *raid {
	t.Helper()
	s, err := Load("../../stories/germany05_02_ramstein_raid.txt")
	if err != nil {
		t.Fatal(err)
	}
	r := &raid{world: &world{t: t, e: NewEngine(s, station), ids: map[string]string{}}, pos: map[string]orb.Point{}, lost: map[string]bool{}, back: map[string]bool{}}
	r.e.Feed.Connected()
	r.e.Feed.Line("0,ReferenceTime=2005-10-20T05:30:00Z")
	r.e.Feed.Line("0,ReferenceLongitude=4,ReferenceLatitude=45")
	r.e.Feed.Line("#0")
	ll := germanMap(t)(raidBull)
	r.e.Feed.Line(fmt.Sprintf("40000001,T=%f|%f|2000|%f|%f,Type=Navaid+Static+Bullseye,Color=Blue,Coalition=Enemies", ll[0]-4, ll[1]-45, raidBull[0], raidBull[1]))
	r.e.Feed.Line(fmt.Sprintf("40000003,T=%f|%f|2000|0|0,Type=Navaid+Static+Bullseye,Color=Red,Coalition=Allies", ll[0], ll[1]-45))
	r.e.Control(true, 1)
	r.put("VENOM 1-1", "VENOM 1", raidHome, 780)
	r.put("VENOM 2-1", "VENOM 2", raidHome, 780)
	r.put("WIZARD 1-1", "WIZARD 1", raidHome, 780)
	r.fly(60)
	r.put("RAIDER 302 | Jedi", "RAIDER 1", raidHome, 780)
	return r
}

func (r *raid) put(name, group string, at orb.Point, altFt float64) {
	ll := germanMap(r.t)(at)
	r.pos[name] = at
	t := fmt.Sprintf("T=%f|%f|%f|0|0|0|%f|%f|0", ll[0]-4, ll[1]-45, altFt/3.28084, at[0], at[1])
	if id := r.ids[name]; id != "" {
		r.e.Feed.Line(id + "," + t)
		return
	}
	r.n++
	r.ids[name] = fmt.Sprintf("%x", r.n+256)
	r.e.Feed.Line(fmt.Sprintf("%s,%s,Type=%s,Pilot=%s,Group=%s", r.ids[name], t, jet, name, group))
}

// fly runs the clock; the raid flies at Ramstein, 240 m/s, or away from it.
func (r *raid) fly(sec int) {
	for i := 0; i < sec; i++ {
		for n, p := range r.pos {
			if !strings.HasPrefix(n, "BLACKJACK") || r.lost[n] {
				continue
			}
			dx, dy := raidHome[0]-p[0], raidHome[1]-p[1]
			d := 240 / math.Hypot(dx, dy)
			if r.back[n] {
				d = -d
			}
			r.put(n, "", orb.Point{p[0] + dx*d, p[1] + dy*d}, 32100)
		}
		r.now++
		r.e.Feed.Line(fmt.Sprintf("#%.0f", r.now))
		if l := r.e.Next(); l != nil {
			r.said = append(r.said, l.ID)
			r.text = append(r.text, r.e.Text(l, l.Says[0].Text))
			r.e.Played(l.ID)
		}
	}
}

func (r *raid) come(groups ...int) {
	a := (81 + 1.1) * math.Pi / 180
	for _, g := range groups {
		for i := 1; i <= 2; i++ {
			at := orb.Point{raidBull[0] + 86*1852*math.Sin(a) + float64(i*300), raidBull[1] + 86*1852*math.Cos(a) + float64(g*900-900)}
			r.put(fmt.Sprintf("BLACKJACK %d-%d", g, i), fmt.Sprintf("BLACKJACK %d", g), at, 32100)
		}
	}
}

func (r *raid) down(names ...string) {
	for _, n := range names {
		r.kill(n)
		r.lost[n] = true
	}
}

// shoot lets a missile go 30 m from the jet, as the recordings show it.
func (r *raid) shoot(name string) {
	ll := germanMap(r.t)(orb.Point{r.pos[name][0] + 30, r.pos[name][1]})
	r.n++
	r.e.Feed.Line(fmt.Sprintf("%x,T=%f|%f|9700|0|0|0|1|1|0,Type=Weapon+Missile,Name=X_65,Color=Red", r.n+256, ll[0]-4, ll[1]-45))
}

func (r *raid) airborne() {
	for _, n := range []string{"WIZARD 1-1", "VENOM 1-1", "RAIDER 302 | Jedi"} {
		r.put(n, "", orb.Point{raidHome[0] + 9000, raidHome[1]}, 9000)
		r.fly(100)
	}
}

func (r *raid) heard(part string) {
	r.t.Helper()
	if !strings.Contains(strings.Join(r.text, "\n"), part) {
		r.t.Errorf("never said %q:\n%s", part, strings.Join(r.text, "\n"))
	}
}

func TestRaidStopped(t *testing.T) {
	r := newRaid(t, "command")
	r.fly(80)
	r.want("2")
	r.airborne()
	r.want("4 5 6")
	r.fly(340)
	r.come(1, 3)
	r.fly(25)
	r.want("7")
	r.heard("Lead bombers bullseye zero eight one, eighty") // the mission's own text says 081, not true north's 073
	r.fly(175)
	r.come(2)
	r.fly(60)
	r.down("BLACKJACK 1-1")
	r.fly(10)
	r.want("10")
	r.fly(300)
	r.want("")
	r.fly(230)
	r.want("8") // the second wave is 125 nm out
	r.down("BLACKJACK 1-2", "BLACKJACK 3-1")
	r.fly(10)
	r.want("11")
	r.down("BLACKJACK 3-2", "BLACKJACK 2-1")
	r.fly(30)
	r.want("")
	r.down("BLACKJACK 2-2")
	r.fly(700)
	r.want("14") // and never 15 or 16
}

func TestRaidGetsThrough(t *testing.T) {
	r := newRaid(t, "command")
	r.fly(700)
	r.come(1, 3)
	r.fly(200)
	r.come(2)
	r.said = nil
	r.fly(790)
	r.want("9") // VENOM never got airborne, so nobody is sent
	r.fly(40)
	for _, n := range []string{"BLACKJACK 1-1", "BLACKJACK 1-2", "BLACKJACK 3-1", "BLACKJACK 3-2"} {
		r.shoot(n)
		r.back[n] = true
	}
	r.fly(120)
	r.want("")
	r.shoot("BLACKJACK 2-1") // 2-2 never fires: the mission does it for it, 48 nm out
	r.fly(210)
	r.back["BLACKJACK 2-1"], r.back["BLACKJACK 2-2"] = true, true
	r.fly(60)
	r.want("15")
	r.fly(545)
	r.want("16")
	r.fly(400)
	for n := range r.back { // home and taken out of the mission: not five kills
		r.down(n)
	}
	r.fly(30)
	r.want("")
}

func TestRaidDarkstar(t *testing.T) {
	r := newRaid(t, "radar")
	r.fly(700)
	r.want("")
	r.come(1, 3)
	r.fly(10)
	r.want("R1")
	r.heard("Raid, raid, raid. bullseye zero eight one, eighty six, thirty two thousand, hot. Blackjacks")
	r.fly(192)
	r.want("R2")
	r.come(2)
	r.fly(12)
	r.want("R3")
	r.heard("second wave. bullseye zero eight one, eighty")
	r.fly(360)
	r.want("R2 R2 R2")
	r.text = nil
	r.fly(430)
	r.want("R2 R2 R2 R2")
	r.shoot("BLACKJACK 1-1")
	r.fly(5)
	r.want("R4")
	r.down("BLACKJACK 1-2", "BLACKJACK 3-1", "BLACKJACK 3-2")
	r.text = nil
	r.fly(100)
	r.want("R2") // the second wave leads now
	r.down("BLACKJACK 2-1", "BLACKJACK 2-2")
	r.fly(600)
	r.want("") // nothing left to point at
}

func TestRaidTowerAndRestart(t *testing.T) {
	r := newRaid(t, "tower")
	r.fly(29)
	r.want("")
	r.fly(3)
	r.want("1")
	r.fly(160)
	r.want("3")
	r.come(1)
	r.fly(5)
	r.shoot("BLACKJACK 1-1")
	r.fly(25)
	r.want("12")
	// A saved state from before the new facts must still load.
	v := r.e.Snapshot()
	v.Facts.Fired, v.Facts.Left = nil, nil
	e := NewEngine(r.e.S, "tower")
	e.Restore(v)
	if e.V.Lines["12"].State != "played" || e.Feed.f.Fired == nil || e.Feed.f.Left == nil {
		t.Error("an older save did not restore")
	}
}

func TestLiveTextMistakes(t *testing.T) {
	head := "title: T\ntheatre: germany\nmission: M\nplayers: P\ncommand: K\nset a: X\n"
	for name, l := range map[string]string{
		"unknown set":   "== 1 | p | command | clock +1:00\nK: at {where b}",
		"unknown tag":   "== 1 | p | command | clock +1:00\nK: at {wher a}",
		"no radar name": "== 1 | p | radar | clock +1:00\nK: hello",
		"fires nothing": "== 1 | p | command | fires b\nK: hello",
	} {
		if _, err := Parse(head + l); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
	if _, err := Parse(head + "== 1 | p | command | inbound a 75\nK: at {where a}, {miles a}"); err != nil {
		t.Error(err)
	}
}

func TestSpokenNumber(t *testing.T) {
	for n, want := range map[int]string{0: "zero", 13: "thirteen", 32: "thirty two", 80: "eighty", 100: "one hundred", 186: "one hundred eighty six"} {
		if got := spokenNumber(n); got != want {
			t.Errorf("%d = %q", n, got)
		}
	}
}

// Shot down after the mission flew its missile for it, before it turned away:
// "not one missile got away" would be false.
func TestRaidFakedLaunchThenKilled(t *testing.T) {
	r := newRaid(t, "command")
	r.fly(700)
	r.come(1)
	r.fly(200)
	r.come(2)
	r.fly(980) // the first pair is inside 48 nm
	r.said = nil
	r.down("BLACKJACK 1-1", "BLACKJACK 1-2", "BLACKJACK 2-1", "BLACKJACK 2-2")
	r.fly(40)
	r.want("15")
	r = newRaid(t, "radar")
	r.fly(700)
	r.come(1)
	r.fly(1180)
	r.said = nil
	r.down("BLACKJACK 1-1", "BLACKJACK 1-2")
	r.fly(100)
	r.want("") // no late "vampire" for a missile nobody saw
}
