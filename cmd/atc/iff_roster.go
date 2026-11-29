package main

import (
	"os"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/vsfg7/atc/pkg/controller"
	"github.com/vsfg7/atc/pkg/iff"
)

// vSFG-7 IFF roster (vsfg7-iff-roster.json, --iff-roster). Each SRS client's
// name is matched to the roster and its live Mode 3 read from the SRS client
// list (srs_names.go), so the tower can give a pilot their assigned squawk at
// startup and check it again at taxi. No file, a bad file or a pilot not on
// the roster = the replies are unchanged.

var iffRoster struct {
	mu      sync.Mutex
	r       *iff.Roster
	modTime time.Time
	checked time.Time
}

// currentRoster loads the roster on first use and re-reads it when the file
// changes (checked at most every 30 s). A bad edit keeps the last good roster.
func currentRoster() *iff.Roster {
	iffRoster.mu.Lock()
	defer iffRoster.mu.Unlock()
	if flagIFFRoster == "" || time.Since(iffRoster.checked) < 30*time.Second {
		return iffRoster.r
	}
	iffRoster.checked = time.Now()
	st, err := os.Stat(flagIFFRoster)
	if err != nil {
		if iffRoster.r != nil {
			log.Warn().Str("path", flagIFFRoster).Msg("IFF roster file gone - keeping the last one loaded")
		}
		return iffRoster.r
	}
	if !st.ModTime().After(iffRoster.modTime) {
		return iffRoster.r
	}
	iffRoster.modTime = st.ModTime()
	r, err := iff.Load(flagIFFRoster)
	if err != nil {
		log.Error().Err(err).Str("path", flagIFFRoster).Msg("IFF roster not loaded - squawk assignment uses the previous roster, if any")
		return iffRoster.r
	}
	iffRoster.r = r
	log.Info().Str("path", flagIFFRoster).Int("pilots", len(r.Entries)).Msg("IFF roster loaded")
	return r
}

// squawkFor is the controller's SquawkFn: the assigned code and live
// transponder of the SRS client origin.
func squawkFor(origin string) controller.SquawkInfo {
	if origin == "" {
		return controller.SquawkInfo{}
	}
	// The live code is filled in for every client (the emergency 7700 check
	// needs it); Assigned only for a rostered pilot.
	radio := srsNames.radioOf(origin)
	info := controller.SquawkInfo{Unit: radio.Unit, Reported: radio.Has}
	if radio.Has {
		info.Current = radio.IFF.Squawk()
	}
	r := currentRoster()
	name := srsNames.name(origin)
	if r == nil || name == "" {
		return info
	}
	if e, ok := r.Match(name); ok {
		info.Assigned, info.Pilot = e.Mode3, e.Label()
	}
	return info
}
