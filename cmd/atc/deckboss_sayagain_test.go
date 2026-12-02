package main

import (
	"testing"
	"time"
)

func TestDeckbossGarbledRequest(t *testing.T) {
	yes := []string{
		"macv035, greenjet.",
		"tech pass is radar 2032, green jet.",
		"deckbus 032 requests startup.",
		"hey, techpass raider 032 green jet.",
		"zzz raider 035 under tension cat 1.",
	}
	no := []string{
		"yeah, i was gonna set my course line.",
		"raider 302, copy airborne, contact marshal.",
		"green jet.", // no number: could be anyone, not a modex-bearing request
		"copy on get 2, 032.",
		"deck boss, raider 302 airborne.",
	}
	for _, s := range yes {
		if !deckbossGarbledRequest(s) {
			t.Errorf("%q should be a garbled request", s)
		}
	}
	for _, s := range no {
		if deckbossGarbledRequest(s) {
			t.Errorf("%q should not be a garbled request", s)
		}
	}
}

func TestDeckbossSayAgainCooldown(t *testing.T) {
	sayAgainLast = time.Time{}
	now := time.Now()
	if !deckbossSayAgainDue(now) {
		t.Fatal("first say-again should be due")
	}
	if deckbossSayAgainDue(now.Add(5 * time.Second)) {
		t.Error("second within the cooldown should not be due")
	}
	if !deckbossSayAgainDue(now.Add(deckbossSayAgainCooldown + time.Second)) {
		t.Error("after the cooldown it should be due again")
	}
}
