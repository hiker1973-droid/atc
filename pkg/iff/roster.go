// Package iff ties SRS clients to the vSFG-7 Mode 3 roster
// (vsfg7-iff-roster.json, the same file the DCSServerBot plugin reads).
// The tower hands each rostered pilot their assigned squawk at startup and
// again at taxi if they are not on it (controller SetSquawkFn).
package iff

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var octalCode = regexp.MustCompile(`^[0-7]{4}$`)

// Entry is one pilot on the roster.
type Entry struct {
	Mode3       string  `json:"mode3"`
	Callsign    *string `json:"callsign"`
	Pilot       string  `json:"pilot"`
	SRSName     string  `json:"srsName"`
	Aircraft    string  `json:"aircraft"`
	Provisional bool    `json:"provisional"`
}

// Label is "Venom 203 | Yoda", or just the pilot when there is no callsign.
func (e Entry) Label() string {
	if e.Callsign != nil && *e.Callsign != "" {
		return *e.Callsign + " | " + e.Pilot
	}
	return e.Pilot
}

// Roster is the loaded roster file.
type Roster struct {
	byCode    map[string]Entry
	bySRSName map[string]Entry
	byPilot   map[string]Entry
	Entries   []Entry
}

func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func pilotPart(name string) string {
	if i := strings.LastIndex(name, "|"); i >= 0 {
		name = name[i+1:]
	}
	return normalize(name)
}

// FormatMode3 turns the SRS integer into a 4-digit squawk. ok=false means off / not reported.
func FormatMode3(n int) (string, bool) {
	if n < 0 {
		return "", false
	}
	return fmt.Sprintf("%04d", n), true
}

// Load reads and checks a roster file: every code octal, no code used twice.
func Load(path string) (*Roster, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

// Parse is Load on bytes already read.
func Parse(raw []byte) (*Roster, error) {
	var file struct {
		Pilots []Entry `json:"pilots"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("roster: %w", err)
	}
	r := &Roster{
		byCode: map[string]Entry{}, bySRSName: map[string]Entry{}, byPilot: map[string]Entry{},
		Entries: file.Pilots,
	}
	var problems []string
	for _, e := range file.Pilots {
		if !octalCode.MatchString(e.Mode3) {
			problems = append(problems, fmt.Sprintf("%s: %q is not a valid squawk (0-7 only)", e.Label(), e.Mode3))
		}
		if other, dup := r.byCode[e.Mode3]; dup {
			problems = append(problems, fmt.Sprintf("%s: code %s already used by %s", e.Label(), e.Mode3, other.Label()))
		}
		r.byCode[e.Mode3] = e
		if e.SRSName != "" {
			r.bySRSName[normalize(e.SRSName)] = e
		}
		if e.Pilot != "" {
			r.byPilot[normalize(e.Pilot)] = e
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("roster problems:\n  - %s", strings.Join(problems, "\n  - "))
	}
	return r, nil
}

// Match finds a pilot by SRS name: full name first, then the part after '|'.
func (r *Roster) Match(srsName string) (Entry, bool) {
	if r == nil {
		return Entry{}, false
	}
	if e, ok := r.bySRSName[normalize(srsName)]; ok {
		return e, true
	}
	e, ok := r.byPilot[pilotPart(srsName)]
	return e, ok
}

// ByCode finds who a Mode 3 code is assigned to.
func (r *Roster) ByCode(mode3 int) (Entry, bool) {
	code, ok := FormatMode3(mode3)
	if !ok || r == nil {
		return Entry{}, false
	}
	e, ok := r.byCode[code]
	return e, ok
}

// Transponder is the "iff" block of an SRS client's RadioInfo.
type Transponder struct {
	Control int  `json:"control"`
	Mode1   int  `json:"mode1"`
	Mode2   int  `json:"mode2"`
	Mode3   int  `json:"mode3"`
	Mode4   bool `json:"mode4"`
	Status  int  `json:"status"` // 0 off, 1 normal, 2 ident
}

// Squawk is the current Mode 3 as "1507", or "" when off / not reported.
func (t Transponder) Squawk() string {
	if t.Status == 0 {
		return ""
	}
	s, _ := FormatMode3(t.Mode3)
	return s
}
