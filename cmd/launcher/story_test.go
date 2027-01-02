package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoryStartStopPlay(t *testing.T) {
	old := rootDir
	rootDir = t.TempDir()
	defer func() { rootDir = old }()
	b, err := os.ReadFile("../../stories/old/germany_01_iron_hand.txt")
	if err != nil {
		t.Fatal(err)
	}
	os.Mkdir(filepath.Join(rootDir, "stories"), 0755)
	os.WriteFile(filepath.Join(rootDir, "stories", "germany_01_iron_hand.txt"), b, 0644)
	mission := func(name string) {
		p := filepath.Join(rootDir, name)
		os.WriteFile(p, nil, 0644)
		os.WriteFile(filepath.Join(rootDir, "current_mission.txt"), []byte(p), 0644)
	}
	do := func(h http.HandlerFunc, q string) int {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/x?"+q, nil))
		return w.Code
	}
	const start = "story=germany_01_iron_hand"
	mission("other.miz")
	if c := do(handleStoryStart, start); c != http.StatusConflict {
		t.Fatalf("wrong mission: %d", c)
	}
	if c := do(handleStoryPlay, "line=1"); c != http.StatusConflict {
		t.Fatalf("play before start: %d", c)
	}
	mission("vSFG7_GCW_01_IRON_HAND_v1.18.miz")
	if c := do(handleStoryStart, start); c != 200 || !readStoryControl().Run {
		t.Fatalf("start: %d %+v", c, readStoryControl())
	}
	if c := do(handleStoryPlay, "line=20"); c != 200 || readStoryControl().Play != "20" {
		t.Fatalf("play: %d %+v", c, readStoryControl())
	}
	if c := do(handleStoryPlay, "line=99"); c != 404 {
		t.Fatalf("unknown line: %d", c)
	}
	if c := do(handleStoryStop, ""); c != 200 || readStoryControl().Run {
		t.Fatalf("stop: %d %+v", c, readStoryControl())
	}
	if c := do(handleStoryStart, "story=nope"); c != 404 {
		t.Fatalf("unknown story: %d", c)
	}
}

// White Night shows a line only once it has been on the air.
func TestHiddenStoryShowsPlayedLinesOnly(t *testing.T) {
	old := rootDir
	rootDir = t.TempDir()
	defer func() { rootDir = old }()
	b, err := os.ReadFile("../../stories/kola_wn01_cold_open.txt")
	if err != nil {
		t.Fatal(err)
	}
	os.Mkdir(filepath.Join(rootDir, "stories"), 0755)
	os.WriteFile(filepath.Join(rootDir, "stories", "kola_wn01_cold_open.txt"), b, 0644)
	w := httptest.NewRecorder()
	handleStory(w, httptest.NewRequest("GET", "/api/story", nil))
	if s := w.Body.String(); strings.Contains(s, "amming") || strings.Contains(s, "Jammer") || strings.Contains(s, `"says":null`) {
		t.Errorf("before the start: %s", s)
	}
	os.WriteFile(filepath.Join(rootDir, "radio_story.json"), []byte(`{"story":"kola_wn01_cold_open","run":true,"session":5}`), 0644)
	os.WriteFile(filepath.Join(rootDir, "radio_story_command.json"),
		[]byte(`{"station":"command","saved":{"story":"kola_wn01_cold_open","session":5,"lines":{"1":{"state":"played","at":9},"8":{"state":"due"}}}}`), 0644)
	w = httptest.NewRecorder()
	handleStory(w, httptest.NewRequest("GET", "/api/story", nil))
	if s := w.Body.String(); !strings.Contains(s, "Thirteen Backfires") || strings.Contains(s, "amming") {
		t.Errorf("after line 1: %s", s)
	}
}
