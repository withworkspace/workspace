package ops

import (
	"sync"

	"github.com/withworkspace/workspace/internal/execlog"
	"github.com/withworkspace/workspace/internal/mission"
)

// A mission read as a machine (mission.MachineOf): its route's phase,
// what's beside it, and what's wrong with it as one. Nothing's kept of
// it, and nothing acts on it: the daemon says each problem once, in the
// workspace's log, as it builds the mission's row, so where today's
// records leave a mission with no one on it can be counted.

// machineSaid is the problems the daemon has said of each mission, while
// they stand: one that goes and comes back is said again.
type machineSaid struct {
	mu   sync.Mutex
	said map[string]map[string]bool // slug → problem keys
}

// noteMachine says what's newly wrong with a mission as a machine, in the
// workspace's log. Only the daemon does: a command's read of the same
// mission would say it again each time it's run.
func (w *Workspace) noteMachine(s mission.Snapshot) {
	if w.opts.Life == nil {
		return
	}
	slug := s.M.Slug
	mc := mission.MachineOf(s)
	now := map[string]bool{}
	for _, p := range mc.Problems {
		now[p.Key()] = true
	}
	w.machine.mu.Lock()
	before := w.machine.said[slug]
	if w.machine.said == nil {
		w.machine.said = map[string]map[string]bool{}
	}
	if len(now) == 0 {
		delete(w.machine.said, slug)
	} else {
		w.machine.said[slug] = now
	}
	w.machine.mu.Unlock()
	for _, p := range mc.Problems {
		if !before[p.Key()] {
			execlog.Note(w.Root(), "machine "+slug, "%s at %s (route %s): %s", p.Kind, p.Path, mc.Route.Path, p.Text)
		}
	}
}
