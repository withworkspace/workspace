package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/mission"
)

// The daemon says each thing wrong with a mission as a machine once in the
// workspace's log, while it stands, and again if it goes and comes back;
// a command's read says nothing.
func TestNoteMachine_SaysAProblemOnceWhileItStands(t *testing.T) {
	w, _, _ := workFixture(t, "")
	said := func() int {
		b, _ := os.ReadFile(filepath.Join(w.Root(), ".ws", "exec.log"))
		return strings.Count(string(b), "machine cache")
	}
	snap := func() mission.Snapshot {
		m, err := w.Missions.Load("cache")
		if err != nil {
			t.Fatal(err)
		}
		brief, _ := w.Missions.ReadBrief("cache")
		return mission.Snapshot{M: m, State: mission.Active, Brief: brief, Now: time.Now()}
	}
	leave := func(since time.Duration) {
		t.Helper()
		if _, err := w.Missions.Update("cache", func(m *mission.Mission) error {
			m.Moving = nil
			if since > 0 {
				m.Moving = &mission.Moving{Step: 1, Since: time.Now().Add(-since)}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	leave(time.Hour)
	if got := mission.MachineOf(snap()).Problems; len(got) != 1 || got[0].Kind != mission.ProblemStale {
		t.Fatalf("a moving mark an hour old: problems %+v", got)
	}

	w.noteMachine(snap())
	if n := said(); n != 0 {
		t.Fatalf("a command's read said %d things", n)
	}
	w.opts.Life = context.Background() // the daemon
	w.noteMachine(snap())
	w.noteMachine(snap())
	if n := said(); n != 1 {
		t.Fatalf("said %d times while it stood, want once", n)
	}
	leave(0)
	w.noteMachine(snap())
	leave(time.Hour)
	w.noteMachine(snap())
	if n := said(); n != 2 {
		t.Fatalf("said %d times after it went and came back, want twice", n)
	}
}
