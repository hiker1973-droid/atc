package main

import "testing"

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
