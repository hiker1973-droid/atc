package airfield

import (
	"strings"
	"time"
)

// TheatreKey is the canonical name for a map name, the same keys the
// launcher uses for its regions: caucasus, germany, iraq, syria, kola, pg.
// Like FieldsForMap, an unknown name is the Persian Gulf.
func TheatreKey(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "ca", "caucasus", "blacksea", "black-sea", "black sea":
		return "caucasus"
	case "germany", "de", "coldwargermany", "cold-war-germany", "cwg":
		return "germany"
	case "iraq", "iq", "or":
		return "iraq"
	case "syria", "sy", "easternmed", "eastern-med", "eastern med", "emed":
		return "syria"
	case "kola", "ko", "kolapeninsula", "kola-peninsula", "arctic", "kola-foothold", "kolafoothold", "kola-fh", "kolafh":
		return "kola"
	}
	return "pg"
}

// MissionUTCOffset is the fixed offset DCS uses between a theatre's
// in-mission local clock and the UTC Tacview publishes as mission time.
// Measured on the live rigs 2026-12-20 (mission start_time + elapsed against
// Tacview's time): Kola +3:00, Caucasus +4:00. Syria/Iraq +3 and Germany +1
// are DCS's standard map offsets, not yet checked on a rig. PG keeps the
// +3:30 the dashboard has always used (operator's Tacview setting, unchecked).
func MissionUTCOffset(theatre string) time.Duration {
	switch theatre {
	case "kola", "syria", "iraq":
		return 3 * time.Hour
	case "caucasus":
		return 4 * time.Hour
	case "germany":
		return 1 * time.Hour
	}
	return 3*time.Hour + 30*time.Minute
}

// TheatreOfICAO is the theatre whose tower list holds a field; Marshal,
// Deckboss and Paddles name only an --airfield. A field in no list is "pg".
func TheatreOfICAO(icao string) string {
	icao = strings.ToUpper(strings.TrimSpace(icao))
	for _, t := range []string{"caucasus", "germany", "iraq", "syria", "kola"} {
		for _, af := range FieldsForMap(t) {
			if af.ICAO == icao {
				return t
			}
		}
	}
	for _, af := range KolaFoothold { // Foothold Kola's extra field (Andoya) is in no other list
		if af.ICAO == icao {
			return "kola"
		}
	}
	return "pg"
}
