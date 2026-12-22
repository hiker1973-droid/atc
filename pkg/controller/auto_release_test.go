package controller

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestAutoReleaseDelayRange(t *testing.T) {
	for i := 0; i < 1000; i++ {
		if d := autoReleaseDelay(); d < 15*time.Second || d > 20*time.Second {
			t.Fatalf("delay %v outside 15-20 s", d)
		}
	}
}

// While one jet is lined up waiting for its release, a second is held short:
// not lined up behind it, not cleared over it. The lined-up jet goes first
// even when the second taxied (and so queued) before it.
func TestSecondJetHeldWhileFirstLinedUp(t *testing.T) {
	for _, call := range []string{"holding short runway 27", "ready for takeoff"} {
		t.Run(call, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c, sent := proactiveController(t)
			say := func(s string) string {
				c.HandleRequest(ctx, ParseIntent("Test Tower, "+s, "Test Tower"))
				return (*sent)[len(*sent)-1]
			}
			say("Raider 12, request taxi")
			if got := say("Raider 11, holding short runway 27"); !strings.Contains(got, "line up and wait") {
				t.Fatalf("first jet -> %q", got)
			}
			first := c.airfieldState.Get("Raider 11")
			if wait := time.Until(first.AutoReleaseAt); wait < 14*time.Second || wait > 20*time.Second {
				t.Errorf("release armed %v ahead, want 15-20 s", wait)
			}
			if got := say("Raider 12, " + call); !strings.Contains(got, "spacing") {
				t.Fatalf("second jet -> %q, want a spacing hold", got)
			}
			n := len(*sent)
			c.checkConflicts(ctx)
			if len(*sent) != n {
				t.Fatalf("released inside the gap: %q", (*sent)[n:])
			}
			first.AutoReleaseAt = time.Now().Add(-time.Second)
			c.checkConflicts(ctx)
			if len(*sent) != n+1 || !strings.HasPrefix((*sent)[n], "Raider 11") {
				t.Fatalf("want Raider 11 cleared first, got %q", (*sent)[n:])
			}
		})
	}
}
