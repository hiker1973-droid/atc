package controller

import "testing"

// Calls from the Foothold and Night rig logs, 2026-12-10.
func TestFlown20261210(t *testing.T) {
	cases := []struct {
		tower, text, callsign string
		want                  RequestType
	}{
		{"Bodo Tower", "Photo Tower, Venom 021, request permission to taxi to active runway.", "Venom 021", RequestTaxiClear},
		{"Bodo Tower", "Photo tower, Venom 021, requests permission to taxi to active.", "Venom 021", RequestTaxiClear},
		{"Bodo Tower", "Photo Tower, Venom 021, request altimeter.", "Venom 021", RequestWindCheck},
		{"Bodo Tower", "So Tower, Venom 021, radio ops check.", "Venom 021", RequestRadioCheck},
		{"Bodo Tower", "Photo Tower, Venom 021 holding short of active.", "Venom 021", RequestHoldingShort},
		{"Bodo Tower", "Photo Tower, Raider 303, request taxi.", "Raider 303", RequestTaxiClear},
		{"Bodo Tower", "Bolo Tower, Venom 200, request taxi.", "Venom 200", RequestTaxiClear},
		{"Bodo Tower", "Bodo Tower, Venom 021, request radio ops check.", "Venom 021", RequestRadioCheck},
		{"Bodo Tower", "Bodo Tower, Venom 021, repeat, active runway?", "Venom 021", RequestWindCheck},
		{"Bodo Tower", "Bodo Tower, Venom 021, which runway is active?", "Venom 021", RequestWindCheck},
		{"Bodo Tower", "Bodo Tower, Venom 021, request taxi to the active runway.", "Venom 021", RequestTaxiClear},
		{"Evenes Tower", "Inneset Tower, Venom 207 inbound.", "Venom 207", RequestDistanceInitial},
		{"Evenes Tower", "NASA Tower, Venom 207 inbound 10 miles.", "Venom 207", RequestDistanceInitial},
		{"Evenes Tower", "Enneset Tower, Venom 207, ten miles.", "Venom 207", RequestUnknown},
		{"Evenes Tower", "Ennesa Tower, Venom 207, requesting taxi.", "Venom 207", RequestTaxiClear},
	}
	for _, c := range cases {
		got := ParseIntent(c.text, c.tower)
		if got == nil {
			t.Errorf("%q on %s: ignored", c.text, c.tower)
			continue
		}
		t.Logf("%q -> callsign %q type %d", c.text, got.Callsign, got.Type)
		if got.Callsign != c.callsign {
			t.Errorf("%q: callsign %q, want %q", c.text, got.Callsign, c.callsign)
		}
		if c.want != RequestUnknown && got.Type != c.want {
			t.Errorf("%q: type %d, want %d", c.text, got.Type, c.want)
		}
	}
}

// The loose names must stay tied to their field and to the word "tower".
func TestLooseTowerNamesStayNarrow(t *testing.T) {
	ignored := []struct{ tower, text string }{
		{"Bodo Tower", "So, Venom 021, you copy that?"},
		{"Bodo Tower", "Photo run complete, Venom 021."},
		{"Evenes Tower", "Photo Tower, Venom 021, request taxi."},
		{"Andoya Tower", "So Tower, Venom 021, radio check."},
		{"Evenes Tower", "NASA, Venom 207, checking in."},
	}
	for _, c := range ignored {
		if got := ParseIntent(c.text, c.tower); got != nil {
			t.Errorf("%q on %s: answered as %q", c.text, c.tower, got.Callsign)
		}
	}
}
