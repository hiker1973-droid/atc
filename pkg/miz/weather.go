// Package miz reads DCS .miz files (zip archives containing a Lua-table
// 'mission' entry) and extracts the surface-level weather block. Targeted
// regex parsing, not a full Lua interpreter — the DCS weather block is small
// and stable. Falls back gracefully when fields are missing.
package miz

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Weather is the subset of .miz weather relevant to ATC: surface wind, QNH,
// visibility, ceiling, and temperature. Wind direction is FROM, in true
// degrees — the controller applies MagVar internally.
type Weather struct {
	WindDirTrue float64 // wind FROM, degrees true
	WindKts     float64
	CeilFt      float64 // 25000 sentinel when there is no broken or overcast layer
	Clouds      string  // the cloud preset's name when the mission uses one, e.g. "Scattered Showers 3"
	VisNm       float64 // at sea level: in the fog when the mission has some
	ClearVisNm  float64 // above the fog
	FogTopFt    float64 // MSL, 0 = no fog
	AltInHg     float64
	TempC       float64
	Theatre     string // the mission's map as DCS names it, e.g. "Caucasus", "PersianGulf"
	SourcePath  string
}

// key matches a Lua table key in either serialization DCS writes: the
// bracketed `["qnh"] = 760` of the mission editor, or the bare `qnh = 760` of
// a server re-save. Missions on Training 1 switched to bare keys on
// 2026-09-13, and every regex silently missed — all roles booted with wind,
// QNH, visibility and temperature at zero, and ATIS read "altimeter zero".
func key(name string) string {
	return `(?:\["` + name + `"\]|\b` + name + `)\s*=\s*`
}

var (
	weatherRE    = regexp.MustCompile(key("weather") + `\{`)
	qnhRE        = regexp.MustCompile(key("qnh") + `([\d.]+)`)
	groundWindRE = regexp.MustCompile(`(?s)` + key("atGround") + `\{[^{}]*?` + key("speed") + `([\d.]+)[^{}]*?` + key("dir") + `(\d+)`)
	visRE        = regexp.MustCompile(`(?s)` + key("visibility") + `\{[^{}]*?` + key("distance") + `(\d+)`)
	// DCS's current fog. Only its "manual" form says how thick it is; the
	// automatic modes leave that to the simulator.
	fogRE        = regexp.MustCompile(`(?s)` + key("fog2") + `\{[^{}]*?` + key("manual") + `\{(.*?\}[^{}]*?)\}`)
	fogStepRE    = regexp.MustCompile(`\{([^{}]*)\}`)
	fogTimeRE    = regexp.MustCompile(key("time") + `(-?[\d.]+)`)
	fogVisRE     = regexp.MustCompile(key("visibility") + `([\d.]+)`)
	fogThickRE   = regexp.MustCompile(key("thickness") + `([\d.]+)`)
	cloudsBaseRE = regexp.MustCompile(`(?s)` + key("clouds") + `\{[^{}]*?` + key("base") + `(\d+)`)
	cloudsDenRE  = regexp.MustCompile(`(?s)` + key("clouds") + `\{[^{}]*?` + key("density") + `(\d+)`)
	cloudsPreRE  = regexp.MustCompile(`(?s)` + key("clouds") + `\{[^{}]*?` + key("preset") + `"([^"]+)"`)
	theatreRE    = regexp.MustCompile(key("theatre") + `"([^"]+)"`)
	tempRE       = regexp.MustCompile(`(?s)` + key("season") + `\{[^{}]*?` + key("temperature") + `([-\d.]+)`)
)

// FindNewestMiz returns the most-recently-modified .miz in dir, or an error
// if none exist or the directory is unreadable.
func FindNewestMiz(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var newestMtime int64
	var newestPath string
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".miz" {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		if newestPath == "" || info.ModTime().UnixNano() > newestMtime {
			newestMtime = info.ModTime().UnixNano()
			newestPath = filepath.Join(dir, e.Name())
		}
	}
	if newestPath == "" {
		return "", fmt.Errorf("no .miz files in %s", dir)
	}
	return newestPath, nil
}

// ReadMizWeather opens the .miz at mizPath, extracts the embedded 'mission'
// file, and parses the weather block. Missing fields leave the corresponding
// Weather field at its zero value, except ceiling which gets the 25000ft
// sentinel meaning "no significant cloud".
func ReadMizWeather(mizPath string) (Weather, error) {
	w := Weather{SourcePath: mizPath, CeilFt: 25000}
	zr, err := zip.OpenReader(mizPath)
	if err != nil {
		return w, err
	}
	defer zr.Close()

	var missionFile *zip.File
	for _, f := range zr.File {
		if f.Name == "mission" {
			missionFile = f
			break
		}
	}
	if missionFile == nil {
		return w, fmt.Errorf("no 'mission' entry in %s", filepath.Base(mizPath))
	}
	rc, err := missionFile.Open()
	if err != nil {
		return w, err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return w, err
	}
	s := string(data)
	// theatre is a top-level key, outside the weather block.
	if m := theatreRE.FindStringSubmatch(s); len(m) == 2 {
		w.Theatre = m[1]
	}
	// Bare keys are common words, so start at the weather block rather than
	// risk a `qnh =` or `visibility =` from a trigger script earlier in the file.
	if loc := weatherRE.FindStringIndex(s); loc != nil {
		s = s[loc[0]:]
	}

	if m := qnhRE.FindStringSubmatch(s); len(m) == 2 {
		qnh, _ := strconv.ParseFloat(m[1], 64)
		w.AltInHg = qnh * 0.0393701 // mmHg → inHg
	}
	if m := groundWindRE.FindStringSubmatch(s); len(m) == 3 {
		spd, _ := strconv.ParseFloat(m[1], 64)
		dirGoing, _ := strconv.ParseFloat(m[2], 64)
		w.WindKts = spd * 1.94384 // m/s → kt
		// DCS dir is the direction wind is BLOWING TOWARDS; we want FROM.
		w.WindDirTrue = float64((int(dirGoing)+180)%360)
	}
	if m := visRE.FindStringSubmatch(s); len(m) == 2 {
		dist, _ := strconv.ParseFloat(m[1], 64)
		w.VisNm = dist / 1852.0
		if w.VisNm > 50 {
			w.VisNm = 50
		}
	}
	w.ClearVisNm = w.VisNm
	if visM, topM := fogAtStart(s); visM > 0 && topM > 0 {
		w.FogTopFt = topM * 3.28084
		w.VisNm = min(w.VisNm, visM/1852.0)
	}
	// A cloud preset (density 0 plus a preset name) keeps its layers in DCS's
	// clouds.lua, not the .miz: the ceiling is the lowest broken or overcast
	// layer, moved by the mission's base. Every Training and Foothold mission
	// uses one, and until 2026-10-19 they all read as "no ceiling", the IFR
	// squall line at 800 ft included. Old-style clouds: the base is a ceiling
	// when density > 0.
	if m := cloudsPreRE.FindStringSubmatch(s); len(m) == 2 {
		if p, ok := cloudPresets[m[1]]; ok {
			w.Clouds = strings.TrimSpace(strings.Split(p.Name, " [")[0])
			base := float64(p.First)
			if mb := cloudsBaseRE.FindStringSubmatch(s); len(mb) == 2 {
				base, _ = strconv.ParseFloat(mb[1], 64)
			}
			if ceil, ok := p.ceilingM(base); ok {
				w.CeilFt = ceil * 3.28084
			}
		}
	} else if m := cloudsDenRE.FindStringSubmatch(s); len(m) == 2 {
		den, _ := strconv.Atoi(m[1])
		if den > 0 {
			if mb := cloudsBaseRE.FindStringSubmatch(s); len(mb) == 2 {
				base, _ := strconv.ParseFloat(mb[1], 64)
				w.CeilFt = base * 3.28084 // m → ft
			}
		}
	}
	if m := tempRE.FindStringSubmatch(s); len(m) == 2 {
		t, _ := strconv.ParseFloat(m[1], 64)
		w.TempC = t
	}
	return w, nil
}

// VisAtFt is the visibility at a field: fog lies from sea level to its top, so
// a field above it is clear.
func (w Weather) VisAtFt(elevFt int) float64 {
	if w.FogTopFt > 0 && float64(elevFt) >= w.FogTopFt {
		return w.ClearVisNm
	}
	return w.VisNm
}

// fogAtStart is the manual fog at mission start: visibility and top, metres.
func fogAtStart(s string) (visM, topM float64) {
	block := fogRE.FindStringSubmatch(s)
	if block == nil {
		return 0, 0
	}
	num := func(re *regexp.Regexp, in string) float64 {
		if m := re.FindStringSubmatch(in); m != nil {
			v, _ := strconv.ParseFloat(m[1], 64)
			return v
		}
		return 0
	}
	first := -1.0
	for _, step := range fogStepRE.FindAllStringSubmatch(block[1], -1) {
		if at := num(fogTimeRE, step[1]); first < 0 || at < first {
			first, visM, topM = at, num(fogVisRE, step[1]), num(fogThickRE, step[1])
		}
	}
	return visM, topM
}
