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

// What a step keeps and what's shown of it disagreeing is said only once
// it's stood: what's shown of a pull request is GitHub's word as a page
// just fetched it, and what's kept follows when the daemon next looks.
func TestNoteMachine_SaysADriftOnceItsStood(t *testing.T) {
	w, _, _ := atWait(t, "   - on: the platform team\n")
	at := time.Now()
	w.opts.Now = func() time.Time { return at }
	w.opts.Life = context.Background() // the daemon
	said := func() int {
		b, _ := os.ReadFile(filepath.Join(w.Root(), ".ws", "exec.log"))
		return strings.Count(string(b), "drift at")
	}
	snap := func() mission.Snapshot {
		m, err := w.Missions.Load("cache")
		if err != nil {
			t.Fatal(err)
		}
		brief, _ := w.Missions.ReadBrief("cache")
		return mission.Snapshot{M: m, State: mission.Active, Brief: brief, Now: at}
	}
	ask := func(asked bool) {
		t.Helper()
		if _, err := w.Missions.Update("cache", func(m *mission.Mission) error {
			m.Tasks = nil
			if asked {
				m.Tasks = []mission.Task{{N: 1, Kind: mission.TaskYours, Verb: mission.TaskDo, Step: 2, Text: "Deploy it.", By: "ws", At: at}}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Kept as waiting outside, and asked of you at the step: they disagree.
	ask(true)
	if got := mission.MachineOf(snap()).Problems; len(got) != 1 || got[0].Kind != mission.ProblemDrift {
		t.Fatalf("problems %+v, want a drift", got)
	}
	w.noteMachine(snap())
	at = at.Add(time.Minute)
	w.noteMachine(snap())
	if n := said(); n != 0 {
		t.Fatalf("said %d times before it had stood", n)
	}
	at = at.Add(driftStands)
	w.noteMachine(snap())
	w.noteMachine(snap())
	if n := said(); n != 1 {
		t.Fatalf("said %d times once it had stood, want once", n)
	}
	// Gone and back, it has to stand again.
	ask(false)
	w.noteMachine(snap())
	ask(true)
	w.noteMachine(snap())
	if n := said(); n != 1 {
		t.Fatalf("said %d times as it came back", n)
	}
	at = at.Add(driftStands)
	w.noteMachine(snap())
	if n := said(); n != 2 {
		t.Fatalf("said %d times once it had stood again, want twice", n)
	}
}
