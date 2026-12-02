package main

import (
	"os"
	"path/filepath"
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
		for _, e := range chatterExchanges {
			call, reply := chatterLines(f, e)
			for _, s := range []string{call, reply} {
				if s == "" || filepath.Base(s) == "" || containsBrace(s) {
					t.Errorf("bad line %q", s)
				}
			}
		}
	}
	if len(chatterExchanges) != 23 {
		t.Errorf("%d exchanges, want 23", len(chatterExchanges))
	}
	said, calls := map[string]int{}, map[string]bool{}
	for k, e := range chatterExchanges {
		said[chatterFlightFor(k).name]++
		if calls[e[0]] {
			t.Errorf("repeated call %q", e[0])
		}
		calls[e[0]] = true
	}
	for _, f := range chatterFlights {
		if said[f.name] < 3 {
			t.Errorf("%s has only %d lines", f.name, said[f.name])
		}
	}
	for last, i := -1, 0; i < 500; i++ {
		k := pickChatter(last)
		if last >= 0 && chatterFlightFor(k).name == chatterFlightFor(last).name {
			t.Fatal("same flight twice running")
		}
		last = k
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
