package ops

import (
	"time"

	"github.com/withworkspace/workspace/internal/execlog"
	"github.com/withworkspace/workspace/internal/job"
	"github.com/withworkspace/workspace/internal/mission"
	"github.com/withworkspace/workspace/internal/orchestrator"
)

// Notify tells the orchestrator of an event on a mission, and says whether
// it'll look at it: when it's on, the event is one it looks at
// (mission.OrchestratorTakes), and it hasn't looked at that event already.
// It looks in the workspace's daemon, one run at a time per mission.
func (w *Workspace) Notify(slug string, e mission.OrchestratorEvent) bool {
	who := "orchestrator " + slug
	if !w.Config().OrchestratorEnabled() {
		execlog.Note(w.Root(), who, "not run for %s: [orchestrator] enabled = false", describe(e))
		return false
	}
	m, err := w.Missions.Load(slug)
	if err != nil {
		return false
	}
	if takes, why := mission.OrchestratorTakes(m, e); !takes {
		execlog.Note(w.Root(), who, "not run for %s: %s", describe(e), why)
		return false
	}
	if e.Crew != "" {
		if fresh, err := w.Missions.MarkOrchestrated(slug, e.Crew); err != nil || !fresh {
			execlog.Note(w.Root(), who, "not run for %s: already looked at", describe(e))
			return false
		}
	}
	if w.takes(job.Orchestrate) {
		// Marked as it's asked for, here, not only as the daemon takes
		// the job (a call away, from a command): between the two the
		// mission would read as nobody's, or yours. It stands a minute,
		// for the daemon to take it, which marks its run for as long as
		// a run may be; one it never takes is nobody's again by then.
		_, err := w.Missions.StartOrchestrating(slug, orchestrator.Describe(e.Crew, e.Trigger), orchestrateWithin)
		logFailed(err)
	}
	w.start(job.Job{Kind: job.Orchestrate, Mission: slug, ID: e.Crew, Why: e.Trigger})
	return true
}

// orchestrateWithin is how long the orchestrator has, once it's been
// asked for, to be taken up by the daemon.
const orchestrateWithin = time.Minute

func describe(e mission.OrchestratorEvent) string {
	if e.Crew == "" {
		return e.Trigger
	}
	return e.Crew + " (" + e.Trigger + ")"
}

// TakeMissed takes up the orchestrator's runs that were asked for and
// never taken by a daemon (the command that asked couldn't reach one):
// still marked as asked for, past the minute they had. It's the daemon's
// to call, as time passes. It says which missions.
func (w *Workspace) TakeMissed() []string {
	missions, err := w.Missions.InPlay()
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range missions {
		r := m.Orchestrating
		if r == nil || r.Until.Sub(r.Since) > orchestrateWithin || !w.now().After(r.Until) || !Watched(m) {
			continue
		}
		logFailed(w.Missions.EndOrchestrating(m.Slug, *r))
		if w.start(job.Job{Kind: job.Orchestrate, Mission: m.Slug, Why: "restarted"}) {
			out = append(out, m.Slug)
		}
	}
	return out
}
