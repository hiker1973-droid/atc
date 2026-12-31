package main

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/vsfg7/atc/pkg/airfield"
	"github.com/vsfg7/atc/pkg/controller"
)

func TestMissionClock(t *testing.T) {
	ref := time.Date(2005, 8, 15, 4, 0, 0, 0, time.UTC)
	var m missionClock
	for i, s := range []struct {
		ref    time.Time
		offset float64
		want   bool
	}{
		{ref, 0, false}, {ref, 480, false},
		{ref, 495, false},              // link dropped, same mission
		{ref, 494, false},              // jitter
		{ref, 12, true},                // same mission restarted
		{ref, 13, false},               // once
		{ref.Add(time.Hour), 14, true}, // another mission
		{ref.Add(time.Hour), 15, false},
	} {
		if got := m.restarted(s.ref, s.offset); got != s.want {
			t.Errorf("step %d: got %v", i, got)
		}
	}
}

// The feed as DCS sends it on a restart: the link closes with no "-id" lines
// and the same flights come back with the clock near zero.
func TestTacviewRestartFreesAIFlights(t *testing.T) {
	tacviewReconnect = 50 * time.Millisecond
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := airfield.ETAR
	lon, lat := f.Center[0], f.Center[1]
	session := func(clock int) string {
		var b strings.Builder
		fmt.Fprintf(&b, "0,ReferenceTime=2005-08-15T04:00:00Z\n0,ReferenceLongitude=0\n0,ReferenceLatitude=0\n#%d\n", clock)
		alt := float64(f.ElevationFt) / 3.28084
		fmt.Fprintf(&b, "103,T=%f|%f|%f,Type=Air+FixedWing,Name=FA-18C_hornet,Pilot=Raider 302| X,Group=RAIDER 1\n", lon, lat+0.004, alt)
		fmt.Fprintf(&b, "7702,T=%f|%f|%f,Type=Air+FixedWing,Name=F-15C,Pilot=COLT 1-1,Group=COLT 1\n", lon, lat+0.006, alt)
		fmt.Fprintf(&b, "#%d\n7702,T=%f|%f|\n", clock+1, lon+0.001, lat+0.006)
		return b.String()
	}
	conns := make(chan net.Conn)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns <- c
		}
	}()
	ctrl := controller.NewATCController("Ramstein Tower", f)
	var up int32
	var last int64
	go tacviewLoop(ctx, ln.Addr().String(), ctrl, &up, &last)
	for i, clock := range []int{480, 495, 10} { // first load, link blip, restart
		c := <-conns
		fmt.Fprint(c, session(clock))
		calls := 0
		for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			calls += len(ctrl.PollAICalls(time.Now()))
		}
		c.Close()
		if want := []int{1, 0, 1}[i]; calls != want {
			t.Errorf("load %d: %d calls, want %d", i, calls, want)
		}
	}
}
