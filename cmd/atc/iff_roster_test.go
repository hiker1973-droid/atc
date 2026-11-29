package main

import (
	"os"
	"testing"
	"time"
)

// An UPDATE without RadioInfo keeps the last IFF; a status-0 transponder reads as off.
func TestSRSBookKeepsIFF(t *testing.T) {
	b := &srsNameBook{names: map[string]string{}, radio: map[string]srsRadio{}}
	b.note([]byte(`{"MsgType":2,"Clients":[{"ClientGuid":"g1","Name":"Venom 203 | Yoda","RadioInfo":{"unit":"F-16C_50","iff":{"mode3":1507,"status":1}}}]}`))
	b.note([]byte(`{"MsgType":0,"Client":{"ClientGuid":"g1","Name":"Venom 203 | Yoda"}}`))
	r := b.radioOf("g1")
	if !r.Has || r.IFF.Squawk() != "1507" || r.Unit != "F-16C_50" {
		t.Fatalf("lost IFF: %+v", r)
	}
	b.note([]byte(`{"MsgType":3,"Client":{"ClientGuid":"g1","Name":"Venom 203 | Yoda","RadioInfo":{"unit":"F-16C_50","iff":{"mode3":1507,"status":0}}}}`))
	if s := b.radioOf("g1").IFF.Squawk(); s != "" {
		t.Errorf("status 0 squawk = %q", s)
	}
}

// Deckboss gives a rostered pilot their code when the jet is not on it, and nothing
// when it is or the pilot is not on the roster.
func TestDeckSquawkCode(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/roster.json"
	if err := os.WriteFile(path, []byte(`{"version":1,"pilots":[{"mode3":"1405","callsign":"Raider 319","pilot":"Wilbur","srsName":"Raider 319 | Wilbur","aircraft":"FA-18C_hornet"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	oldFlag, oldBook := flagIFFRoster, srsNames
	defer func() { flagIFFRoster, srsNames = oldFlag, oldBook; iffRoster.r, iffRoster.checked, iffRoster.modTime = nil, time.Time{}, time.Time{} }()
	flagIFFRoster = path
	iffRoster.r, iffRoster.checked, iffRoster.modTime = nil, time.Time{}, time.Time{}
	srsNames = &srsNameBook{names: map[string]string{}, radio: map[string]srsRadio{}}
	srsNames.note([]byte(`{"MsgType":2,"Clients":[` +
		`{"ClientGuid":"w","Name":"Raider 319 | Wilbur","RadioInfo":{"unit":"FA-18C_hornet","iff":{"mode3":1200,"status":1}}},` +
		`{"ClientGuid":"ok","Name":"Wilbur","RadioInfo":{"unit":"FA-18C_hornet","iff":{"mode3":1405,"status":1}}},` +
		`{"ClientGuid":"v","Name":"Visitor","RadioInfo":{"unit":"FA-18C_hornet","iff":{"mode3":1200,"status":1}}}]}`))
	if got := deckSquawkCode("w", "Raider 319", "test"); got != "1405" {
		t.Errorf("wrong code: %q", got)
	}
	if got := deckSquawkCode("ok", "Raider 319", "test"); got != "" {
		t.Errorf("on code: %q", got)
	}
	if got := deckSquawkCode("v", "Visitor", "test"); got != "" {
		t.Errorf("not rostered: %q", got)
	}
}
