package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A bare switch just before a spliced %MIZ_FLAG% swallows it as its value, and
// the launcher then lists a running role as stopped (Spangdahlem Tower,
// 2026-12-30, --tower-chatter). Every role a bat starts must match its own
// process once %MIZ_FLAG% has become --miz-path.
func TestBatRolesMatchWithMizFlag(t *testing.T) {
	bats, _ := filepath.Glob("../../start_*.bat")
	if len(bats) == 0 {
		t.Fatal("no bats found")
	}
	cmdRe := regexp.MustCompile(`(?i)atc\.exe (--[^\r\n]*%MIZ_FLAG%[^\r\n"]*)`)
	varRe := regexp.MustCompile(`%[A-Za-z_]+%`)
	n := 0
	for _, bat := range bats {
		b, err := os.ReadFile(bat)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range cmdRe.FindAllStringSubmatch(string(b), -1) {
			n++
			run := strings.ReplaceAll(m[1], "%MIZ_FLAG%", `--miz-path "C:\Saved Games\x.miz"`)
			run = varRe.ReplaceAllString(run, "x")
			flags, _ := flagSet(splitCmdLine(run))
			if !roleMatchesProc("atc.exe "+m[1], atcProc{PID: 1, flags: flags}) {
				t.Errorf("%s: not recognised when running: %.60s", filepath.Base(bat), m[1])
			}
		}
	}
	if n == 0 {
		t.Fatal("no role lines with %MIZ_FLAG% checked")
	}
	t.Logf("%d role lines", n)
}
