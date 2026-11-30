package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/github"
	"github.com/withworkspace/workspace/internal/job"
	"github.com/withworkspace/workspace/internal/mission"
)

// at checks where the cache mission stands: the step it's at, the phase
// its record keeps there, and that the mission read as a machine has
// nothing wrong with it: what's kept and what its headlines come to
// agree, and somebody's on it.
func at(t *testing.T, w *Workspace, step int, phase string) {
	t.Helper()
	v, err := w.Mission("cache")
	if err != nil {
		t.Fatal(err)
	}
	mc := v.Machine
	if mc.Step != step || mc.Kept == nil || mc.Kept.Name != phase {
		t.Fatalf("at step %d, kept %+v; want step %d, %s (route %s: %s)", mc.Step, mc.Kept, step, phase, mc.Route.Path, mc.Route.Text)
	}
	for _, p := range mc.Problems {
		t.Errorf("at step %d, %s: %s at %s: %s", step, phase, p.Kind, p.Path, p.Text)
	}
	if got, want := v.Headlines[0].Court, mc.Kept.Yield.Court(); got != want {
		t.Errorf("at step %d, %s: its headline is in court %q (%s), its phase in %q", step, phase, got, v.Headlines[0].Text, want)
	}
}

// A mission walked from its first step to its last, through every kind:
// each step keeps its phase as things happen at it, is passed through
// its kind, and at no point do what's kept and what's shown disagree.
func TestWalk_AMissionThroughEveryKindOfStep(t *testing.T) {
	plan := "## Z\n- Shipped.\n## Stops early\n- None.\n## Steps\n" +
		"1. Work: Build it.\n   - in: `frontend/one`\n   - check: `test -f built` passes\n" +
		"2. Verify: It runs.\n   - in: `frontend/one`\n   - check: `test -f built` passes\n" +
		"3. Review: The work.\n" +
		"4. Decide: Ship it now?\n" +
		"5. Wait: The release is cut.\n   - on: you\n" +
		"6. Open Pull Request\n   - in: `frontend/one`\n" +
		"7. Wait: It's deployed.\n   - on: the platform team\n"
	w, _, host := reposFixture(t, plan)
	w.Config().Orchestrator.Dispatch = "auto"
	// The orchestrator's runs are marked as the daemon marks them when it
	// takes one, and do nothing.
	w.opts.Jobs = JobsOf(func(j job.Job) {
		w.Missions.StartOrchestrating(j.Mission, "what "+j.ID+" did", time.Minute) //nolint:errcheck // a mark
	}, job.Orchestrate)
	dir := filepath.Join(w.WS().RepoDir("frontend"), "one")
	done := func(id, note string) string {
		t.Helper()
		w.Missions.SetCrewStatus("cache", id, mission.CrewDone, note)
		return w.CrewDone("cache", id)
	}

	// Work: reached, its crew started; done too soon, the orchestrator's;
	// done, and passed.
	m := mustLoad(t, w, "cache")
	cur, _ := currentStep(w.Missions, m)
	if said := w.reachStep(m, mission.StageState{}, cur); !strings.Contains(said, "started step 1: c1 in frontend/one") {
		t.Fatalf("reached: %q", said)
	}
	at(t, w, 1, mission.CrewStepWorking)
	if said := done("c1", "built"); !strings.Contains(said, "the orchestrator decides what follows") {
		t.Fatalf("done too soon: %q", said)
	}
	at(t, w, 1, mission.CrewStepDeciding)
	// Its run over, with nothing done.
	w.Missions.EndOrchestrating("cache", *mustLoad(t, w, "cache").Orchestrating)
	w.tell("cache", mission.StepEvent{Kind: mission.StepOrchestrated}, AsWS)
	at(t, w, 1, mission.CrewStepIdle)
	os.WriteFile(filepath.Join(dir, "built"), nil, 0o644)
	if said := done("c1", "built, this time"); !strings.Contains(said, "passed step 1") {
		t.Fatalf("done: %q", said)
	}

	// Verify: a verifier started; its done settles it.
	at(t, w, 2, mission.CrewStepWorking)
	if len(host.specs) != 2 {
		t.Fatalf("crew started: %d", len(host.specs))
	}
	if said := done("c2", "verified"); !strings.Contains(said, "passed step 2") {
		t.Fatalf("verified: %q", said)
	}

	// Review, Decide, and a Wait on you: yours, each passed by your say.
	at(t, w, 3, mission.YoursAsked)
	if _, err := w.AnswerTask("cache", 0, AsYou, "Go on"); err != nil {
		t.Fatal(err)
	}
	at(t, w, 4, mission.YoursAsked)
	if _, err := w.AnswerTask("cache", 0, AsYou, "Yes"); err != nil {
		t.Fatal(err)
	}
	at(t, w, 5, mission.WaitToDo)
	if _, err := w.AnswerTask("cache", 0, AsYou, "Done: tagged v1"); err != nil {
		t.Fatal(err)
	}

	// Open Pull Request: it can't be opened here (no GitHub), so it's
	// yours; opened by hand, it's as GitHub's seen to say; merged, passed.
	at(t, w, 6, mission.PRStepYours)
	if _, err := w.AnswerTask("cache", 0, AsYou, "Not yet"); err != nil { // put aside: opened by hand
		t.Fatal(err)
	}
	seen := func(pr github.PR, state mission.PRState) {
		t.Helper()
		pr.Number = 7
		m := mustLoad(t, w, "cache")
		w.WatchPRs([]MissionView{{M: m, State: mission.Active, Capsules: []CapsuleView{{Capsule: m.Capsules[0], Exists: true, PR: &pr, PRS: state}}}})
	}
	seen(github.PR{State: "OPEN", StatusRollup: "pending"}, mission.PROpen)
	if p := phaseOf(t, w, 6); p.Name != mission.PRStepOpen {
		t.Fatalf("its pull request open, checks running = %+v", p)
	}
	seen(github.PR{State: "OPEN", StatusRollup: "success", ReviewDecision: "APPROVED"}, mission.PROpen)
	if p := phaseOf(t, w, 6); p.Name != mission.PRStepReady {
		t.Fatalf("its pull request ready = %+v", p)
	}
	seen(github.PR{}, mission.PRMerged)

	// A Wait on someone else, nobody watching: outside, until you say.
	at(t, w, 7, mission.WaitWaiting)
	if _, err := w.AcceptStage("cache", AsYou, "deployed"); err != nil {
		t.Fatal(err)
	}
	m = mustLoad(t, w, "cache")
	if _, ok := currentStep(w.Missions, m); ok {
		t.Errorf("after its last step, still at one")
	}
	for i := 1; i <= 7; i++ {
		if st := stepOf(t, w, i); !st.Accepted() {
			t.Errorf("step %d wasn't passed: %+v", i, st.Record)
		}
	}
}
