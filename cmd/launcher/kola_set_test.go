package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Kola has a training set and a Foothold set; the loaded mission picks. Uses
// the repo's real start files.
func TestKolaSetFollowsMission(t *testing.T) {
	oldRoot, oldWatch := rootDir, *flagMizWatch
	rolesMu.Lock()
	oldRoles := roles
	rolesMu.Unlock()
	t.Cleanup(func() {
		rootDir, *flagMizWatch = oldRoot, oldWatch
		rolesMu.Lock()
		roles = oldRoles
		rolesMu.Unlock()
	})
	rootDir, _ = filepath.Abs("../..")
	*flagMizWatch = filepath.Join(t.TempDir(), "current_mission.txt")
	discoverRoles()

	for _, x := range []struct{ mission, bat, towers, command, has, hasNot string }{
		{`C:\M\Foothold_Ko_6.6.0_vSFG7_v1.92_05_VFR.miz`, "start_region_kola_foothold.bat", "start_towers_kola_foothold.bat", "vSFG-7 Command (Kola Foothold)", "Rovaniemi Tower", "Evenes Tower"},
		{`C:\Foothold\vSFG-7_Training_Mission_KO_V1.63.miz`, "start_region_kola.bat", "start_towers_kola.bat", "vSFG-7 Command (Kola)", "Evenes Tower", "vSFG-7 Command (Kola Foothold)"},
		{"", "start_region_kola.bat", "start_towers_kola.bat", "vSFG-7 Command (Kola)", "Evenes Tower", "vSFG-7 Command (Kola Foothold)"},
	} {
		if err := os.WriteFile(*flagMizWatch, []byte(x.mission), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := regionBat("kola"); got != x.bat {
			t.Errorf("%q: %s", x.mission, got)
		}
		if _, err := os.Stat(filepath.Join(rootDir, x.bat)); err != nil {
			t.Error(err)
		}
		for _, n := range []string{"Bodo Tower", "Bardufoss Tower"} {
			if r := findRole(n); r == nil || r.Bat != x.towers {
				t.Errorf("%q: %s is %+v", x.mission, n, r)
			}
		}
		got := "," + strings.Join(regionStartRoles("kola"), ",") + ","
		for _, n := range []string{x.command, x.has, "vSFG-7 Guard (Kola)", "Marshal (Kola)"} {
			if !strings.Contains(got, ","+n+",") {
				t.Errorf("%q: no %s in %s", x.mission, n, got)
			}
		}
		if strings.Contains(got, ","+x.hasNot+",") {
			t.Errorf("%q: %s in %s", x.mission, x.hasNot, got)
		}
		if regionBat("syria") != "start_region_syria.bat" {
			t.Error("another theatre changed")
		}
	}
}
