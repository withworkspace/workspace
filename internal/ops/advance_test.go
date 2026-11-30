package ops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/github"
	"github.com/withworkspace/workspace/internal/mission"
)

func phaseOf(t *testing.T, w *Workspace, n int) mission.StepPhase {
	t.Helper()
	p := stepOf(t, w, n).Phase()
	if p == nil {
		t.Fatalf("step %d keeps no phase", n)
	}
	return *p
}

// A Wait's phase is kept on its record from when the mission reaches it,
// each one numbered, and what moves it goes through its kind.
func TestAdvance_KeepsTheStepsPhase(t *testing.T) {
	w, _, _ := atWait(t, "   - on: the release workflow\n   - check: `test -f released` passes\n")
	if p := phaseOf(t, w, 2); p.Name != mission.WaitWatching || p.Yield.Kind != mission.YieldOutside || p.Yield.Who != "the release workflow" || p.Epoch != 1 || p.Since.IsZero() {
		t.Fatalf("reached = %+v", p)
	}
	// A look that finds nothing leaves it where it is.
	w.CheckWaits()
	if p := phaseOf(t, w, 2); p.Name != mission.WaitWatching || p.Epoch != 1 {
		t.Errorf("after a look = %+v", p)
	}

	w, _, _ = atWait(t, "   - on: you\n   - check: `test -f released` passes\n")
	if p := phaseOf(t, w, 2); p.Name != mission.WaitToDo || p.Yield.Kind != mission.YieldDo || p.Epoch != 1 {
		t.Fatalf("reached, on you = %+v", p)
	}
	// Marked done, and not met: to confirming while ws looked, and back.
	m, _ := w.Missions.Load("cache")
	if _, err := w.AnswerTask("cache", m.Asking().N, AsYou, "Done: tagged v2"); err != nil {
		t.Fatal(err)
	}
	if p := phaseOf(t, w, 2); p.Name != mission.WaitToDo || p.Epoch != 3 {
		t.Errorf("after marking it done too soon = %+v, want its third phase, to-do", p)
	}
}

// An event made for a phase the step has since left comes to nothing, and
// one for a step the mission isn't at is refused.
func TestAdvance_DropsWhatsNotForThisPhase(t *testing.T) {
	w, _, _ := atWait(t, "   - on: you\n   - check: `test -f released` passes\n")
	m, _ := w.Missions.Load("cache")
	if _, err := w.AnswerTask("cache", m.Asking().N, AsYou, "Done"); err != nil {
		t.Fatal(err)
	}
	met := []mission.CheckResult{{Check: "`test -f released` passes", Result: mission.CheckMet}}
	// A look begun in its first phase, come back in its third.
	adv, err := w.advance("cache", 2, mission.StepEvent{Kind: mission.StepLooked, Results: met, Epoch: 1}, AsWS)
	if err != nil || adv.Passed || stepOf(t, w, 2).Accepted() {
		t.Errorf("a look for a phase it's left: %+v, %v", adv, err)
	}
	if _, err := w.advance("cache", 3, mission.StepEvent{Kind: mission.StepLooked, Results: met}, AsWS); !errors.Is(err, errStepMoved) {
		t.Errorf("an event for step 3: %v", err)
	}
	if _, err := w.advance("cache", 2, mission.StepEvent{Kind: mission.StepLooked, Results: met, Epoch: 3}, AsWS); err != nil || !stepOf(t, w, 2).Accepted() {
		t.Errorf("a look for the phase it's in: %v", err)
	}
	if _, err := w.advance("cache", 2, mission.StepEvent{Kind: mission.StepLooked, Results: met}, AsWS); !errors.Is(err, errStepMoved) {
		t.Errorf("an event for a step that's passed: %v", err)
	}
}

// A wait nobody's watching is outside until its kind is told time has
// passed: then, once it's waited a while, it's yours to say of.
func TestAdvance_TimePassingMakesAStaleWaitYours(t *testing.T) {
	w, _, _ := atWait(t, "   - on: the platform team\n")
	clock := time.Now()
	w.opts.Now = func() time.Time { return clock }
	lead := func() mission.Headline {
		t.Helper()
		v, err := w.Mission("cache")
		if err != nil {
			t.Fatal(err)
		}
		return v.Headlines[0]
	}
	w.CheckWaits()
	if p := phaseOf(t, w, 2); p.Name != mission.WaitWaiting || p.Epoch != 1 {
		t.Fatalf("a young wait, told of time = %+v", p)
	}
	if h := lead(); h.Court != mission.CourtOutside {
		t.Errorf("a young wait reads as %s: %s", h.Court, h.Text)
	}
	clock = clock.Add(mission.StaleWait + time.Minute)
	w.CheckWaits()
	if p := phaseOf(t, w, 2); p.Name != mission.WaitHappened || p.Yield.Kind != mission.YieldAsk || p.Epoch != 2 {
		t.Fatalf("a stale wait, told of time = %+v", p)
	}
	// Told again, it stays as it is.
	w.CheckWaits()
	if p := phaseOf(t, w, 2); p.Epoch != 2 {
		t.Errorf("told twice = %+v", p)
	}
	if acc, err := w.AcceptStage("cache", AsYou, "deployed"); err != nil || acc.Next != "started step 3: c1 in frontend/two" {
		t.Errorf("marking it done: %+v, %v", acc, err)
	}
}

// A look ws began as you marked a Wait done, and never finished (ws went
// while it ran), is made again once its time is up: the step isn't left
// between your answer and what the look comes to.
func TestAdvance_ALostLookIsMadeAgain(t *testing.T) {
	w, _, _ := atWait(t, "   - on: you\n   - check: `test -f released` passes\n")
	clock := time.Now()
	w.opts.Now = func() time.Time { return clock }
	lost := mission.StepPhase{Name: mission.WaitConfirming, Yield: mission.Yield{Kind: mission.YieldBusy, Who: "ws", Until: clock.Add(5 * time.Minute)}, By: "you", Text: "Done: tagged v2"}
	if _, err := w.Missions.SetPhase("cache", 2, 1, lost); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w.Root(), "released"), nil, 0o644)

	clock = clock.Add(time.Minute)
	w.tickStep(mustLoad(t, w, "cache"), stepOf(t, w, 2))
	if stepOf(t, w, 2).Accepted() {
		t.Fatal("looked again within the look's own time")
	}
	clock = clock.Add(5 * time.Minute)
	w.tickStep(mustLoad(t, w, "cache"), stepOf(t, w, 2))
	st := stepOf(t, w, 2)
	if !st.Accepted() || st.Record.AcceptedBy != "you" || st.Record.Why != "marked done by the user, and `test -f released` is met: tagged v2" {
		t.Errorf("step 2 = %+v", st.Record)
	}
	ds, _ := w.Missions.Decisions("cache")
	if len(ds) == 0 || ds[len(ds)-1].What != "tagged v2" {
		t.Errorf("what you said you did wasn't kept: %+v", ds)
	}
}

// A step reached before phases were kept has none: its kind adopts it as
// its record shows, and it's moved as any other.
func TestAdvance_AdoptsAStepReachedBeforePhasesWereKept(t *testing.T) {
	forget := func(t *testing.T, w *Workspace) {
		t.Helper()
		if _, err := w.Missions.Update("cache", func(m *mission.Mission) error {
			for i := range m.Stages {
				m.Stages[i].Phase = nil
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	w, _, _ := atWait(t, "   - on: the release workflow\n   - check: `test -f released` passes\n")
	forget(t, w)
	if said, err := w.CheckWait("cache", AsYou); err != nil || !strings.HasPrefix(said, "Not yet") {
		t.Fatalf("a look: %q, %v", said, err)
	}
	os.WriteFile(filepath.Join(w.Root(), "released"), nil, 0o644)
	if said, err := w.CheckWait("cache", AsYou); err != nil || !strings.Contains(said, "Passed step 2") {
		t.Errorf("a look once it's happened: %q, %v", said, err)
	}

	w, _, _ = atWait(t, "   - on: you\n")
	forget(t, w)
	if a, err := w.AnswerTask("cache", mustLoad(t, w, "cache").Asking().N, AsYou, "Done: tagged v2"); err != nil || a.Next != "started step 3: c1 in frontend/two" {
		t.Errorf("marking it done: %+v, %v", a, err)
	}
}

// Steps that are yours keep their phase too: asked, in the way their kind
// waits on you, and what you answer passes them through their kind.
func TestAdvance_StepsOfYours(t *testing.T) {
	plan := "## Z\n- Fixed.\n## Stops early\n- None.\n## Steps\n1. Work: find it.\n   - in: `frontend/one`\n2. Review: the findings.\n3. Decide: is it the cause?\n4. Work: fix it.\n   - in: `frontend/one`\n"
	w, _, _ := reposFixture(t, plan)
	c, _ := w.Missions.StartCrew("cache", "shell", "")
	w.Missions.SetCrewProcess("cache", c.ID, 1, "frontend/one")
	w.Missions.JoinStage("cache", c.ID, 1)
	w.Missions.SetCrewStatus("cache", c.ID, mission.CrewDone, "found")
	if _, err := w.AcceptStage("cache", AsOrchestrator, "found"); err != nil {
		t.Fatal(err)
	}
	if p := phaseOf(t, w, 2); p.Name != mission.YoursAsked || p.Yield.Kind != mission.YieldLook || p.Epoch != 1 {
		t.Fatalf("at the review = %+v", p)
	}
	if a, err := w.AnswerTask("cache", 0, AsYou, "Not yet"); err != nil || a.Next != "step 2 stays yours" || stepOf(t, w, 2).Accepted() {
		t.Fatalf("not yet: %+v, %v", a, err)
	}
	if a, err := w.AnswerTask("cache", 0, AsYou, "Go on"); err != nil || a.Next != "step 3 waits for the user's decision" {
		t.Fatalf("going on: %+v, %v", a, err)
	}
	if st := stepOf(t, w, 2); !st.Accepted() || st.Record.Why != "the user went on" {
		t.Errorf("step 2 = %+v", st.Record)
	}
	if p := phaseOf(t, w, 3); p.Name != mission.YoursAsked || p.Yield.Kind != mission.YieldAsk {
		t.Fatalf("at the decision = %+v", p)
	}
	if _, err := w.AnswerTask("cache", 0, AsYou, "Yes, the cache"); err != nil {
		t.Fatal(err)
	}
	if st := stepOf(t, w, 3); !st.Accepted() || st.Record.AcceptedBy != "you" || st.Record.Why != "decided: Yes, the cache" {
		t.Errorf("step 3 = %+v", st.Record)
	}
	ds, _ := w.Missions.Decisions("cache")
	if len(ds) == 0 || ds[len(ds)-1].What != "Yes, the cache" {
		t.Errorf("the decision wasn't kept: %+v", ds)
	}
}

// An Open Pull Request step's phase follows its pull request, as ws sees
// GitHub say it stands, and its merge passes the step through its kind.
func TestAdvance_OpenPullRequest(t *testing.T) {
	w, _, _ := prFixture(t)
	// Reached before phases were kept: adopted where its records show.
	if _, _, _, p, kept, ok := w.machineStep("cache"); !ok || kept != 0 || p.Name != mission.PRStepOpen {
		t.Fatalf("adopted as %+v (kept %d, %v)", p, kept, ok)
	}
	watchPR(t, w, github.PR{State: "OPEN", StatusRollup: "failure"})
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepRed || p.Yield.Kind != mission.YieldDo || p.Epoch != 1 {
		t.Errorf("checks failing = %+v", p)
	}
	watchPR(t, w, github.PR{State: "OPEN", StatusRollup: "success", ReviewDecision: "REVIEW_REQUIRED"})
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepOpen || p.Yield.Kind != mission.YieldOutside || p.Epoch != 2 {
		t.Errorf("waiting for review = %+v", p)
	}
	// Said again where it stands (the daemon, each minute), it stays.
	w.stood("cache")
	if p := phaseOf(t, w, 1); p.Epoch != 2 {
		t.Errorf("stood again = %+v", p)
	}
	pr := github.PR{Number: 5}
	m := mustLoad(t, w, "cache")
	w.WatchPRs([]MissionView{{M: m, State: mission.Review, Capsules: []CapsuleView{{Capsule: m.Capsules[0], Exists: true, PR: &pr, PRS: mission.PRMerged}}}})
	if st := stepOf(t, w, 1); !st.Accepted() || st.Record.AcceptedBy != "ws" || st.Record.Why != "frontend/one's pull request merged" {
		t.Errorf("merged: step 1 = %+v", st.Record)
	}
	if p := phaseOf(t, w, 2); p.Name != mission.YoursAsked {
		t.Errorf("then, at the review = %+v", p)
	}
}
