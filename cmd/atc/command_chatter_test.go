package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChatterAllowed(t *testing.T) {
	n := &chatterNet{players: map[string]bool{}}
	dir, now := t.TempDir(), time.Now()
	const freq = 399.125 // not used by other tests' TX guards
	if chatterAllowed(n, freq, dir, now) {
		t.Error("no players: want silence")
	}
	n.note([]byte(`{"MsgType":2,"Clients":[{"ClientGuid":"a","RadioInfo":{"unit":"External AWACS"}}]}`))
	if n.playerCount() != 0 {
		t.Error("a bot is not a player")
	}
	n.note([]byte(`{"MsgType":3,"Client":{"ClientGuid":"b","RadioInfo":{"unit":"FA-18C_hornet"}}}`))
	if !chatterAllowed(n, freq, dir, now) {
		t.Error("a player and a quiet net: want chatter allowed")
	}
	n.noteAudio("Halo-1-1")
	if !n.lastHeard().IsZero() {
		t.Error("a made-up flight's own audio must not count as heard")
	}
	n.noteAudio("Raider 302 | Jedi")
	if chatterAllowed(n, freq, dir, time.Now()) {
		t.Error("just heard a pilot: want silence")
	}
	later := time.Now().Add(chatterQuiet + time.Second)
	if !chatterAllowed(n, freq, dir, later) {
		t.Error("net quiet again: want chatter allowed")
	}
	end := beginTX(freq)
	if chatterAllowed(n, freq, dir, later) {
		t.Error("we are transmitting: want silence")
	}
	end()
	if err := os.WriteFile(filepath.Join(dir, chatterOffFile), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if chatterAllowed(n, freq, dir, later.Add(time.Minute)) {
		t.Error("off file: want silence")
	}
	n.note([]byte(`{"MsgType":5,"Client":{"ClientGuid":"b"}}`))
	if n.playerCount() != 0 {
		t.Error("a client who left is still counted")
	}
}

func TestChatterNamesAndLines(t *testing.T) {
	if len(chatterFlights) != 7 {
		t.Errorf("%d flights, want 7", len(chatterFlights))
	}
	for _, f := range chatterFlights {
		if !isChatterCall(f.name) {
			t.Errorf("%s not recognised", f.name)
		}
	}
	for theatre, want := range map[string]int{"caucasus": 36, "kola": 36, "kola-foothold": 36, "syria": 35} {
		list := chatterFor(theatre)
		if len(list) != want {
			t.Errorf("%s: %d exchanges, want %d", theatre, len(list), want)
		}
		for _, e := range list {
			first, answer := chatterLines(chatterFlights[e.flight], e)
			if first == "" || answer == "" || containsBrace(first+answer) {
				t.Errorf("%s: bad line %q / %q", theatre, first, answer)
			}
			if theatre != "caucasus" && strings.Contains(first+answer, "Batumi") {
				t.Errorf("%s names Batumi", theatre)
			}
		}
		for last, i := -1, 0; i < 500; i++ {
			e := pickChatter(list, last)
			if e.flight == last {
				t.Fatal("same flight twice running")
			}
			last = e.flight
		}
	}
	if isChatterCall("Raider 302 | Jedi") || isChatterCall("vSFG-7-Command") {
		t.Error("a real client taken for a made-up flight")
	}
}

func containsBrace(s string) bool {
	for _, r := range s {
		if r == '{' || r == '}' {
			return true
		}
	}
	return false
}
