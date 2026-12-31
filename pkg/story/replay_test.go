package story

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ironHand(t *testing.T) *Story {
	t.Helper()
	s, err := Load("../../stories/old/germany_01_iron_hand.txt")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// replay runs a recording through both stations' engines, each line taking
// 12 s of air, and returns "seconds id" for each line played or skipped.
func replay(t *testing.T, r io.Reader) (played, skipped []string) {
	t.Helper()
	s := ironHand(t)
	es := []*Engine{NewEngine(s, "command"), NewEngine(s, "tower")}
	busy := []float64{0, 0}
	for _, e := range es {
		e.Feed.Connected()
		e.Control(true, 1)
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		l := strings.TrimPrefix(sc.Text(), "\ufeff")
		for i, e := range es {
			e.Feed.Line(l)
			if !strings.HasPrefix(l, "#") || e.Feed.f.Now < busy[i] {
				continue
			}
			if n := e.Next(); n != nil {
				played = append(played, fmt.Sprintf("%.0f %s", e.Feed.f.Now, n.ID))
				e.Played(n.ID)
				busy[i] = e.Feed.f.Now + 20
			}
		}
	}
	for _, e := range es {
		for id, st := range e.V.Lines {
			if st.State == "skipped" {
				skipped = append(skipped, id+" "+st.Why)
			}
		}
	}
	return played, skipped
}

func TestReplayRecordings(t *testing.T) {
	files, _ := filepath.Glob(os.Getenv("STORY_ACMI"))
	for _, f := range files {
		r, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		var in io.Reader = r
		if strings.HasSuffix(f, ".gz") {
			in, _ = gzip.NewReader(r)
		}
		p, sk := replay(t, in)
		t.Logf("%s\n  played %v\n  skipped %v", filepath.Base(f), p, sk)
		r.Close()
	}
}
