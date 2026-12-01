package ops

import (
	"sync"
	"time"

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
	// seen is when each problem that has to stand before it's said was
	// first seen, while it stands.
	seen map[string]map[string]time.Time
}

// driftStands is how long what a step keeps and what's shown of it have
// to disagree before the daemon says so. What's shown of a pull request
// is GitHub's word as a page just fetched it; what's kept follows when
// the daemon next looks (WatchPRs: as the fetch brings news, or within
// WatchPRsEvery), so for that long they may differ with nothing wrong.
const driftStands = WatchPRsEvery + time.Minute

// noteMachine says what's newly wrong with a mission as a machine, in the
// workspace's log. Only the daemon does: a command's read of the same
// mission would say it again each time it's run.
func (w *Workspace) noteMachine(s mission.Snapshot) {
	if w.opts.Life == nil {
		return
	}
	slug := s.M.Slug
	mc := mission.MachineOf(s)
	at := w.now()
	w.machine.mu.Lock()
	before, first := w.machine.said[slug], w.machine.seen[slug]
	now, seen := map[string]bool{}, map[string]time.Time{}
	var say []mission.Problem
	for _, p := range mc.Problems {
		k := p.Key()
		if (p.Kind == mission.ProblemDrift || p.Kind == mission.ProblemBehind) && !before[k] {
			// Said once it's stood: until then it's only been seen.
			since, ok := first[k]
			if !ok {
				since = at
			}
			if seen[k] = since; at.Sub(since) < driftStands {
				continue
			}
		}
		if now[k] = true; !before[k] {
			say = append(say, p)
		}
	}
	if w.machine.said == nil {
		w.machine.said, w.machine.seen = map[string]map[string]bool{}, map[string]map[string]time.Time{}
	}
	w.machine.said[slug], w.machine.seen[slug] = now, seen
	if len(now) == 0 {
		delete(w.machine.said, slug)
	}
	if len(seen) == 0 {
		delete(w.machine.seen, slug)
	}
	w.machine.mu.Unlock()
	for _, p := range say {
		execlog.Note(w.Root(), "machine "+slug, "%s at %s (route %s): %s", p.Kind, p.Path, mc.Route.Path, p.Text)
	}
}
