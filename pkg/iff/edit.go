package iff

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// File is the whole roster file, kept as written so an edit from the
// launcher keeps the note and the squadron blocks.
type File struct {
	Version int              `json:"version"`
	Note    string           `json:"note,omitempty"`
	Blocks  map[string]Block `json:"blocks,omitempty"`
	Pilots  []Entry          `json:"pilots"`
}

// Block is a squadron's code range, keyed by callsign word ("RAIDER").
type Block struct {
	Unit       string    `json:"unit"`
	Mode3Range [2]string `json:"mode3Range"`
}

// OverflowRange takes pilots whose squadron block is full or who have no
// block (visitors, new flights).
var OverflowRange = [2]string{"1600", "1677"}

// ReadFile reads a roster file for editing. A missing file is an empty roster.
func ReadFile(path string) (*File, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &File{Version: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("roster: %w", err)
	}
	return &f, nil
}

// Bytes renders the file one pilot per line, the layout the squadron edits by hand.
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	b.WriteString("{\n")
	fmt.Fprintf(&b, "  \"version\": %d,\n", max(f.Version, 1))
	if f.Note != "" {
		n, _ := json.Marshal(f.Note)
		fmt.Fprintf(&b, "  \"note\": %s,\n", n)
	}
	if len(f.Blocks) > 0 {
		keys := make([]string, 0, len(f.Blocks))
		for k := range f.Blocks {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteString("  \"blocks\": {\n")
		for i, k := range keys {
			kj, _ := json.Marshal(k)
			vj, _ := json.Marshal(f.Blocks[k])
			sep := ","
			if i == len(keys)-1 {
				sep = ""
			}
			fmt.Fprintf(&b, "    %s: %s%s\n", kj, vj, sep)
		}
		b.WriteString("  },\n")
	}
	b.WriteString("  \"pilots\": [\n")
	for i, e := range f.Pilots {
		ej, _ := json.Marshal(e)
		sep := ","
		if i == len(f.Pilots)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "    %s%s\n", ej, sep)
	}
	b.WriteString("  ]\n}\n")
	return b.Bytes()
}

// Save checks the file (Parse) and writes it atomically.
func (f *File) Save(path string) error {
	raw := f.Bytes()
	if _, err := Parse(raw); err != nil {
		return err
	}
	return WriteRaw(path, raw)
}

// WriteRaw checks raw as a roster and writes it atomically (fleet sync).
func WriteRaw(path string, raw []byte) error {
	if _, err := Parse(raw); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func octal(s string) (int, bool) {
	if !octalCode.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 8, 32)
	return int(n), err == nil
}

// NextFree is the first unused code for a callsign word: its squadron block
// first, then OverflowRange. overflow reports a code from OverflowRange.
func (f *File) NextFree(word string) (code string, overflow bool, err error) {
	used := map[string]bool{}
	for _, e := range f.Pilots {
		used[e.Mode3] = true
	}
	scan := func(rng [2]string) string {
		lo, ok1 := octal(rng[0])
		hi, ok2 := octal(rng[1])
		if !ok1 || !ok2 {
			return ""
		}
		for n := lo; n <= hi; n++ {
			c := fmt.Sprintf("%04o", n)
			if !used[c] {
				return c
			}
		}
		return ""
	}
	if blk, ok := f.Blocks[strings.ToUpper(word)]; ok {
		if c := scan(blk.Mode3Range); c != "" {
			return c, false, nil
		}
	}
	if c := scan(OverflowRange); c != "" {
		return c, true, nil
	}
	return "", false, fmt.Errorf("no free code left in the %s block or %s-%s", strings.ToUpper(word), OverflowRange[0], OverflowRange[1])
}

// AddResult says what Add did.
type AddResult struct {
	Entry    Entry `json:"entry"`
	Updated  bool  `json:"updated"`  // the pilot was already on the roster
	Overflow bool  `json:"overflow"` // squadron block full: code from OverflowRange
}

// Add puts a pilot on the roster, or updates them if their pilot name is
// already there (keeping their code unless mode3 is given). callsign may be
// "" for a pilot without one yet. mode3 "" = next free code.
func (f *File) Add(callsign, pilot, aircraft, mode3 string, provisional bool) (AddResult, error) {
	callsign = strings.Join(strings.Fields(callsign), " ")
	pilot = strings.Join(strings.Fields(pilot), " ")
	if pilot == "" {
		return AddResult{}, fmt.Errorf("pilot name is required")
	}
	idx := -1
	for i, e := range f.Pilots {
		if normalize(e.Pilot) == normalize(pilot) {
			idx = i
		}
	}
	res := AddResult{Updated: idx >= 0}
	if mode3 == "" && idx >= 0 {
		mode3 = f.Pilots[idx].Mode3
	}
	if mode3 == "" {
		word := ""
		if fs := strings.Fields(callsign); len(fs) > 0 {
			word = fs[0]
		}
		c, over, err := f.NextFree(word)
		if err != nil {
			return AddResult{}, err
		}
		mode3, res.Overflow = c, over
	}
	if !octalCode.MatchString(mode3) {
		return AddResult{}, fmt.Errorf("%q is not a valid squawk (four digits, 0-7 only)", mode3)
	}
	for i, e := range f.Pilots {
		if i != idx && e.Mode3 == mode3 {
			return AddResult{}, fmt.Errorf("code %s is already %s", mode3, e.Label())
		}
	}
	e := Entry{Mode3: mode3, Pilot: pilot, Aircraft: aircraft, Provisional: provisional, SRSName: pilot}
	if callsign != "" {
		cs := callsign
		e.Callsign = &cs
		e.SRSName = callsign + " | " + pilot
	}
	if idx >= 0 {
		f.Pilots[idx] = e
	} else {
		f.Pilots = append(f.Pilots, e)
	}
	sort.SliceStable(f.Pilots, func(i, j int) bool { return f.Pilots[i].Mode3 < f.Pilots[j].Mode3 })
	res.Entry = e
	return res, nil
}

// Remove takes a pilot off the roster by pilot name.
func (f *File) Remove(pilot string) bool {
	for i, e := range f.Pilots {
		if normalize(e.Pilot) == normalize(pilot) {
			f.Pilots = append(f.Pilots[:i], f.Pilots[i+1:]...)
			return true
		}
	}
	return false
}
