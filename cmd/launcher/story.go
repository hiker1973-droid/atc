package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/vsfg7/atc/pkg/story"
)

// The Radio Story tab (operator 2026-12-30: "make a separate tab so I can
// start it in the night server"). It writes radio_story.json, which Command
// and the home tower read each second (cmd/atc/radio_story.go), and shows what
// they report back.

type storyControl struct {
	Story   string `json:"story"`
	Run     bool   `json:"run"`
	Session int64  `json:"session"`
	Play    string `json:"play"`
	PlayAt  int64  `json:"playAt"`
}

type storyReport struct {
	Station string      `json:"station"`
	Updated int64       `json:"updated"`
	Note    string      `json:"note,omitempty"`
	Saved   story.Saved `json:"saved"`
}

// storyStationView is one station as the page needs it.
type storyStationView struct {
	Up    bool                       `json:"up"` // reported in the last 15 s
	Note  string                     `json:"note,omitempty"`
	Now   float64                    `json:"now"` // mission seconds
	Pilot bool                       `json:"pilot"`
	Lines map[string]story.LineState `json:"lines"`
}

type storyView struct {
	Control  storyControl                `json:"control"`
	Stories  []*story.Story              `json:"stories"`
	Fits     map[string]bool             `json:"fits"` // story id -> its mission is loaded
	Mission  string                      `json:"mission"`
	Errors   []string                    `json:"errors,omitempty"`
	Stations map[string]storyStationView `json:"stations"`
}

var storyMu sync.Mutex

func storyControlPath() string { return filepath.Join(rootDir, "radio_story.json") }

func readStoryControl() (c storyControl) {
	if b, err := os.ReadFile(storyControlPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

// saveStoryControl swaps the file in whole: a role may be reading it.
func saveStoryControl(c storyControl) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp := storyControlPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, storyControlPath())
}

func buildStoryView() storyView {
	v := storyView{Control: readStoryControl(), Fits: map[string]bool{}, Stations: map[string]storyStationView{}, Stories: []*story.Story{}}
	all, errs := story.Dir(filepath.Join(rootDir, "stories"))
	for _, e := range errs {
		v.Errors = append(v.Errors, e.Error())
	}
	watch := *flagMizWatch
	if watch == "" {
		watch = filepath.Join(rootDir, "current_mission.txt")
	}
	if p := currentMissionFromHook(watch); p != "" {
		v.Mission = filepath.Base(p)
	}
	for _, s := range all {
		v.Stories = append(v.Stories, s)
		v.Fits[s.ID] = v.Mission == "" || s.Fits(v.Mission)
	}
	for _, key := range []string{"command", "tower", "radar"} {
		var r storyReport
		b, err := os.ReadFile(filepath.Join(rootDir, "radio_story_"+key+".json"))
		if err != nil || json.Unmarshal(b, &r) != nil {
			v.Stations[key] = storyStationView{}
			continue
		}
		sv := storyStationView{Up: time.Since(time.Unix(r.Updated, 0)) < 15*time.Second, Note: r.Note,
			Now: r.Saved.Facts.Now, Pilot: r.Saved.Facts.Pilot > 0}
		if r.Saved.Session == v.Control.Session && r.Saved.Story == v.Control.Story {
			sv.Lines = r.Saved.Lines
		}
		v.Stations[key] = sv
	}
	for _, s := range v.Stories {
		if s.Hidden {
			hideUnplayed(s, v)
		}
	}
	return v
}

// hideUnplayed takes out what has not been on the air yet.
func hideUnplayed(s *story.Story, v storyView) {
	for _, l := range s.Lines {
		if v.Control.Story != s.ID || v.Stations[l.Station].Lines[l.ID].State != "played" {
			l.Says, l.When, l.Part = []story.Say{}, "", "Not played yet"
		}
	}
}

func handleStory(w http.ResponseWriter, _ *http.Request) { writeJSON(w, buildStoryView()) }

func handleStoryStart(w http.ResponseWriter, r *http.Request) {
	storyMu.Lock()
	defer storyMu.Unlock()
	id := r.URL.Query().Get("story")
	v := buildStoryView()
	fits, known := v.Fits[id]
	if !known {
		http.Error(w, "no such story", http.StatusNotFound)
		return
	}
	if !fits {
		http.Error(w, "The server has "+v.Mission+" loaded. This story is for another mission.", http.StatusConflict)
		return
	}
	if err := saveStoryControl(storyControl{Story: id, Run: true, Session: time.Now().UnixMilli()}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"status": "started"})
}

func handleStoryStop(w http.ResponseWriter, _ *http.Request) {
	storyMu.Lock()
	defer storyMu.Unlock()
	c := readStoryControl()
	c.Run = false
	if err := saveStoryControl(c); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"status": "stopped"})
}

// handleStoryPlay asks for one line now, whatever it was waiting for.
func handleStoryPlay(w http.ResponseWriter, r *http.Request) {
	storyMu.Lock()
	defer storyMu.Unlock()
	c := readStoryControl()
	if !c.Run {
		http.Error(w, "Start the story first.", http.StatusConflict)
		return
	}
	id := r.URL.Query().Get("line")
	for _, s := range buildStoryView().Stories {
		if s.ID != c.Story {
			continue
		}
		for _, l := range s.Lines {
			if l.ID == id {
				c.Play, c.PlayAt = id, time.Now().UnixMilli()
				if err := saveStoryControl(c); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				writeJSON(w, map[string]string{"status": "asked"})
				return
			}
		}
	}
	http.Error(w, "no such line", http.StatusNotFound)
}

func serveStoryUI(w http.ResponseWriter, _ *http.Request) {
	data, err := uiFS.ReadFile("story.html")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}
