package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTankerAltParse(t *testing.T) {
	c, ok := tankerAltParse("2026-12-12 17:00:00.000 INFO SCRIPTING: [TankerAlt] CS=Texaco 2-1 MOVE ft=28000 from=24000 hold=30")
	if !ok || c.CS != "Texaco 2-1" || c.Kind != "MOVE" || c.Ft != 28000 || c.From != 24000 || c.Hold != 30 {
		t.Fatalf("got %+v %v", c, ok)
	}
	if _, ok := tankerAltParse("[TankerAlt] CS=Shell 1-1 RETURN ft=22000 from=31000 hold=30"); !ok {
		t.Fatal("RETURN not parsed")
	}
	if _, ok := tankerAltParse("something else"); ok {
		t.Fatal("matched")
	}
}

func TestTankerAltText(t *testing.T) {
	m := tankerAltText(tankerAltCall{CS: "Texaco 2-1", Kind: "MOVE", Ft: 28000, From: 24000, Hold: 30}, "Texaco two one", false)
	for _, want := range []string{"Texaco two one", "angels two eight", "basket", "angels two four in thirty minutes"} {
		if !strings.Contains(m, want) {
			t.Errorf("%q missing from %q", want, m)
		}
	}
	if b := tankerAltText(tankerAltCall{Kind: "MOVE", Ft: 31000, From: 22000, Hold: 30}, "Shell one one", true); !strings.Contains(b, "boom") || !strings.Contains(b, "angels three one") {
		t.Errorf("boom text: %q", b)
	}
	if r := tankerAltText(tankerAltCall{Kind: "RETURN", Ft: 24000}, "Texaco two one", false); !strings.Contains(r, "returning to angels two four") {
		t.Errorf("return text: %q", r)
	}
}

func TestTankerAltTail(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dcs.log")
	first := "old [TankerAlt] CS=Texaco 2-1 MOVE ft=18000 from=24000 hold=30\n"
	os.WriteFile(p, []byte(first+"x [TankerAlt] CS=Shell 1-1 MOVE ft=31000 from=22000 hold=30\nx [TankerAlt] CS=Shell 1-1 RETU"), 0o644)
	got, off := tankerAltTail(p, int64(len(first)))
	if len(got) != 1 || got[0].CS != "Shell 1-1" {
		t.Fatalf("got %+v", got)
	}
	os.WriteFile(p, []byte(first+"x [TankerAlt] CS=Shell 1-1 MOVE ft=31000 from=22000 hold=30\nx [TankerAlt] CS=Shell 1-1 RETURN ft=22000 from=31000 hold=30\n"), 0o644)
	got, _ = tankerAltTail(p, off)
	if len(got) != 1 || got[0].Kind != "RETURN" {
		t.Fatalf("finished line: %+v", got)
	}
}
