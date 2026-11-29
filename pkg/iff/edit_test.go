package iff

import (
	"path/filepath"
	"testing"
)

func TestAddAssignsNextFreeOctal(t *testing.T) {
	f := &File{Version: 1,
		Blocks: map[string]Block{"VENOM": {Unit: "421st FS", Mode3Range: [2]string{"1500", "1517"}}},
	}
	for _, c := range []string{"1500", "1501", "1502", "1503", "1504", "1505", "1506", "1507"} {
		if _, err := f.Add("Venom 2"+c[3:], "P"+c, "F-16C_50", c, false); err != nil {
			t.Fatal(err)
		}
	}
	res, err := f.Add("Venom 299", "Newbie", "F-16C_50", "", false)
	if err != nil || res.Entry.Mode3 != "1510" || res.Overflow {
		t.Fatalf("next after 1507 should be 1510: %+v %v", res, err)
	}
	if res.Entry.SRSName != "Venom 299 | Newbie" {
		t.Errorf("srsName %q", res.Entry.SRSName)
	}
	res, err = f.Add("Hawk 101", "Visitor", "", "", true)
	if err != nil || res.Entry.Mode3 != "1600" || !res.Overflow {
		t.Fatalf("unknown flight should overflow to 1600: %+v %v", res, err)
	}
	// Update keeps the code.
	res, err = f.Add("Venom 300", "newbie", "F-16C_50", "", false)
	if err != nil || !res.Updated || res.Entry.Mode3 != "1510" {
		t.Fatalf("update: %+v %v", res, err)
	}
	if _, err := f.Add("", "Dup", "", "1510", false); err == nil {
		t.Error("duplicate code accepted")
	}
	if _, err := f.Add("", "Bad", "", "1508", false); err == nil {
		t.Error("non-octal accepted")
	}
	if !f.Remove("Visitor") || f.Remove("Visitor") {
		t.Error("remove")
	}
}

func TestSaveRoundTrip(t *testing.T) {
	f := &File{Version: 1, Note: "n", Blocks: map[string]Block{"RAIDER": {Unit: "x", Mode3Range: [2]string{"1400", "1417"}}}}
	f.Add("Raider 302", "Jedi", "FA-18C_hornet", "", false)
	p := filepath.Join(t.TempDir(), "r.json")
	if err := f.Save(p); err != nil {
		t.Fatal(err)
	}
	r, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := r.Match("Raider 302 | Jedi"); !ok || e.Mode3 != "1400" {
		t.Errorf("round trip: %+v", e)
	}
	g, _ := ReadFile(p)
	if g.Note != "n" || g.Blocks["RAIDER"].Unit != "x" {
		t.Errorf("note/blocks lost: %+v", g)
	}
}

func TestRealRosterBytesRoundTrip(t *testing.T) {
	p := repoRoster(t)
	f, err := ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(f.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, over, _ := f.NextFree("Raider"); !over {
		t.Error("Raider block 1400-1417 is full on the real roster; expected overflow")
	}
}
