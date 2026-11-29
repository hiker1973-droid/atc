package iff

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func repoRoster(t *testing.T) string {
	_, file, _, _ := runtime.Caller(0)
	p := filepath.Join(filepath.Dir(file), "..", "..", "vsfg7-iff-roster.json")
	if _, err := os.Stat(p); err != nil {
		t.Skip("no vsfg7-iff-roster.json in the repo root")
	}
	return p
}

func TestLoadRealRoster(t *testing.T) {
	r, err := Load(repoRoster(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Entries) < 20 {
		t.Fatalf("only %d entries", len(r.Entries))
	}
}

func TestBadRosters(t *testing.T) {
	_, err := Parse([]byte(`{"pilots":[{"mode3":"1408","pilot":"A"}]}`))
	if err == nil || !strings.Contains(err.Error(), "not a valid squawk") {
		t.Fatalf("1408: %v", err)
	}
	_, err = Parse([]byte(`{"pilots":[{"mode3":"1400","pilot":"A"},{"mode3":"1400","pilot":"B"}]}`))
	if err == nil || !strings.Contains(err.Error(), "already used") {
		t.Fatalf("dup: %v", err)
	}
}

func TestMatch(t *testing.T) {
	r, err := Parse([]byte(`{"pilots":[{"mode3":"1507","callsign":"Venom 203","pilot":"Yoda","srsName":"Venom 203 | Yoda"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Venom 203 | Yoda", "yoda", "  VENOM 203 |  Yoda ", "Venom 230 | Yoda"} {
		if e, ok := r.Match(n); !ok || e.Mode3 != "1507" {
			t.Errorf("Match(%q) = %v %v", n, e, ok)
		}
	}
	if _, ok := r.Match("Raider 302 | Jedi"); ok {
		t.Error("Jedi matched")
	}
	if e, ok := r.ByCode(1507); !ok || e.Pilot != "Yoda" {
		t.Error("ByCode")
	}
}

func TestFormatMode3(t *testing.T) {
	if s, ok := FormatMode3(12); !ok || s != "0012" {
		t.Errorf("12 -> %q", s)
	}
	if _, ok := FormatMode3(-1); ok {
		t.Error("-1 ok")
	}
	if (Transponder{Mode3: 1507, Status: 0}).Squawk() != "" {
		t.Error("status 0 should read as off")
	}
	if (Transponder{Mode3: 1507, Status: 2}).Squawk() != "1507" {
		t.Error("ident should still read the code")
	}
}
