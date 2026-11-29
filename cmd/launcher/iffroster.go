package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"path/filepath"
	"sync"
	"time"

	"github.com/vsfg7/atc/pkg/iff"
)

// IFF roster editor (Pilots page). vsfg7-iff-roster.json sits next to the
// launcher and atc.exe (--iff-roster); towers give rostered pilots their
// squawk at startup and taxi and re-read the file within 30 s of a change.
// An add or remove here is written locally, then pushed to every rig in
// --fleet so all three servers hold the same roster.

func iffRosterFile() string { return filepath.Join(rootDir, "vsfg7-iff-roster.json") }

var iffRosterMu sync.Mutex

type iffRosterReq struct {
	Op          string `json:"op"` // add | remove | sync | replace (fleet sync)
	Callsign    string `json:"callsign"`
	Pilot       string `json:"pilot"`
	Aircraft    string `json:"aircraft"`
	Mode3       string `json:"mode3"`
	Provisional bool   `json:"provisional"`
	Raw         string `json:"raw"`
}

func handleIFFRoster(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		iffRosterMu.Lock()
		f, err := iff.ReadFile(iffRosterFile())
		iffRosterMu.Unlock()
		out := map[string]any{"canEdit": who(r).Admin, "path": iffRosterFile()}
		if err != nil {
			out["error"] = err.Error()
		} else {
			out["roster"] = f
			if _, perr := iff.Parse(f.Bytes()); perr != nil {
				out["error"] = perr.Error()
			}
		}
		writeJSON(w, out)
		return
	}
	if code, err := controlAllowed(r); err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	var req iffRosterReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if req.Op == "replace" { // another rig's launcher syncing its roster here
		iffRosterMu.Lock()
		err := iff.WriteRaw(iffRosterFile(), []byte(req.Raw))
		iffRosterMu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	out, code, err := editIFFRoster(req)
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	// Unlocked: this rig may be in --fleet too and gets its own replace.
	out["sync"] = syncIFFRoster(out["raw"].([]byte))
	delete(out, "raw")
	writeJSON(w, out)
}

// editIFFRoster applies an add or remove and saves the file.
func editIFFRoster(req iffRosterReq) (map[string]any, int, error) {
	iffRosterMu.Lock()
	defer iffRosterMu.Unlock()
	f, err := iff.ReadFile(iffRosterFile())
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	out := map[string]any{"ok": true}
	switch req.Op {
	case "add":
		res, err := f.Add(req.Callsign, req.Pilot, req.Aircraft, req.Mode3, req.Provisional)
		if err != nil {
			return nil, http.StatusBadRequest, err
		}
		out["result"] = res
	case "sync": // push this rig's roster to the fleet unchanged
	case "remove":
		if !f.Remove(req.Pilot) {
			return nil, http.StatusNotFound, fmt.Errorf("%s is not on the roster", req.Pilot)
		}
	default:
		return nil, http.StatusBadRequest, fmt.Errorf("unknown op %q", req.Op)
	}
	if err := f.Save(iffRosterFile()); err != nil {
		return nil, http.StatusBadRequest, err
	}
	out["roster"] = f
	out["raw"] = f.Bytes()
	return out, http.StatusOK, nil
}

// syncIFFRoster pushes the roster to every fleet rig. Returns rig -> "ok" or the error.
func syncIFFRoster(raw []byte) map[string]string {
	body, _ := json.Marshal(iffRosterReq{Op: "replace", Raw: string(raw)})
	res := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	c := &http.Client{Timeout: 8 * time.Second}
	for _, rig := range fleetRigs {
		wg.Add(1)
		go func(rig Rig) {
			defer wg.Done()
			msg := "ok"
			resp, err := c.Post(fmt.Sprintf("http://%s:%d/api/iff-roster", rig.Host, rig.Port), "application/json", bytes.NewReader(body))
			if err != nil {
				msg = err.Error()
			} else {
				if resp.StatusCode != http.StatusOK {
					b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
					msg = fmt.Sprintf("%s: %s", resp.Status, bytes.TrimSpace(b))
				}
				resp.Body.Close()
			}
			mu.Lock()
			res[rig.Label] = msg
			mu.Unlock()
		}(rig)
	}
	wg.Wait()
	return res
}
