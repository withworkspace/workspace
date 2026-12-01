package ops

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/github"
	"github.com/withworkspace/workspace/internal/job"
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
	if err := w.Missions.AtStep("cache", 2, nil, func(*mission.Mission, mission.StageState) (*mission.StepPhase, error) { return &lost, nil }); err != nil {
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

	// A Review reached by a build that kept no record of a step of yours,
	// only its task: a daemon starting adopts it as asked of you, and
	// your answer passes it, with or without that.
	for _, restarted := range []bool{true, false} {
		plan := "## Z\n- Fixed.\n## Stops early\n- None.\n## Steps\n1. Work: find it.\n   - in: `frontend/one`\n2. Review: the findings.\n3. Decide: is it the cause?\n"
		w, _, _ := reposFixture(t, plan)
		c, _ := w.Missions.StartCrew("cache", "shell", "")
		w.Missions.SetCrewProcess("cache", c.ID, 1, "frontend/one")
		w.Missions.JoinStage("cache", c.ID, 1)
		w.Missions.SetCrewStatus("cache", c.ID, mission.CrewDone, "found")
		if _, err := w.AcceptStage("cache", AsOrchestrator, "found"); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Missions.Update("cache", func(m *mission.Mission) error {
			m.Stages = slices.DeleteFunc(m.Stages, func(r mission.StageRecord) bool { return r.N == 2 })
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if st := stepOf(t, w, 2); st.Record != nil || !st.Current {
			t.Fatalf("couldn't make a step with no record: %+v", st)
		}
		if restarted {
			w.Restarted()
			if p := phaseOf(t, w, 2); p.Name != mission.YoursAsked || p.Yield.Kind != mission.YieldLook || p.Epoch != 1 {
				t.Errorf("adopted as the daemon started = %+v", p)
			}
		}
		if a, err := w.AnswerTask("cache", 0, AsYou, "Go on"); err != nil || a.Next != "step 3 waits for the user's decision" {
			t.Errorf("going on (restarted %v): %+v, %v", restarted, a, err)
		}
		if st := stepOf(t, w, 2); !st.Accepted() || st.Record.Why != "the user went on" {
			t.Errorf("step 2 (restarted %v) = %+v", restarted, st.Record)
		}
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
	// Red, the orchestrator's asked for (deciding, while its run lasts),
	// and with that over and nothing done about it, it's yours.
	watchPR(t, w, github.PR{State: "OPEN", StatusRollup: "failure"})
	red := phaseOf(t, w, 1)
	if red.Name != mission.PRStepRed || red.Yield.Kind != mission.YieldDo {
		t.Errorf("checks failing = %+v", red)
	}
	watchPR(t, w, github.PR{State: "OPEN", StatusRollup: "success", ReviewDecision: "REVIEW_REQUIRED"})
	open := phaseOf(t, w, 1)
	if open.Name != mission.PRStepOpen || open.Yield.Kind != mission.YieldOutside || open.Epoch != red.Epoch+1 {
		t.Errorf("waiting for review = %+v", open)
	}
	// A write of its record that changes nothing it rests on leaves it.
	w.Missions.Update("cache", func(m *mission.Mission) error { m.Dispatches++; return nil })
	if p := phaseOf(t, w, 1); p.Epoch != open.Epoch {
		t.Errorf("after another write = %+v", p)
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

// A Work step's phase follows what happens at it: crew at work, ws
// checking, the orchestrator looking, yours to say of its checks, crew
// queued, and passed through its kind.
func TestAdvance_AWorkStepsLife(t *testing.T) {
	w, _, dir := workFixture(t, "1. unmet: nothing keeps a lookup")
	w.cur.cfg.Missions.MaxRounds = 2
	stands := func() string {
		t.Helper()
		_, _, _, p, _, ok := w.machineStep("cache")
		if !ok {
			t.Fatal("not at a step whose kind is a machine")
		}
		return p.Name
	}
	done := func(note string) {
		w.Missions.SetCrewStatus("cache", "c1", mission.CrewDone, note)
		w.CrewDone("cache", "c1")
	}
	// Reached before phases were kept, its crew at work.
	w.Missions.CrewHook("cache", "c1", mission.Hook{Prompted: true})
	if at := stands(); at != mission.CrewStepWorking {
		t.Fatalf("crew at work: %s", at)
	}
	// Round 1, unmet: the orchestrator's (its run, here, is over at once).
	done("cached")
	if p := phaseOf(t, w, 1); p.Name == mission.CrewStepChecking || p.Name == mission.CrewStepWorking {
		t.Errorf("after round 1 = %+v", p)
	}
	// Round 2 is the last: yours.
	done("cached, again")
	if p := phaseOf(t, w, 1); p.Name != mission.CrewStepYours || p.Yield.Kind != mission.YieldAsk {
		t.Fatalf("after round 2 = %+v", p)
	}
	// Sent back: fresh crew queued for you.
	m := mustLoad(t, w, "cache")
	if _, err := w.AnswerTask("cache", m.Asking().N, AsYou, mission.ChecksSendBack); err != nil {
		t.Fatal(err)
	}
	if p := phaseOf(t, w, 1); p.Name != mission.CrewStepQueued {
		t.Errorf("sent back = %+v", p)
	}
	// Round 3, yours again, and passed as it is: through its kind.
	os.WriteFile(filepath.Join(dir, "cache.go"), []byte("package cache\n"), 0o644)
	done("cached, a third time")
	m = mustLoad(t, w, "cache")
	if _, err := w.AnswerTask("cache", m.Asking().N, AsYou, mission.ChecksPass); err != nil {
		t.Fatal(err)
	}
	if st := stepOf(t, w, 1); !st.Accepted() || st.Record.AcceptedBy != "you" {
		t.Errorf("step 1 = %+v", st.Record)
	}
}

// Checks all met pass a Work step through its kind, for ws.
func TestAdvance_ChecksMetPassAWorkStep(t *testing.T) {
	w, _, dir := workFixture(t, "1. met: cache.go keeps each lookup")
	os.WriteFile(filepath.Join(dir, "cache.go"), []byte("package cache\n"), 0o644)
	w.Missions.SetCrewStatus("cache", "c1", mission.CrewDone, "cached")
	if said := w.CrewDone("cache", "c1"); !strings.Contains(said, "passed step 1") {
		t.Fatalf("CrewDone said %q", said)
	}
	if st := stepOf(t, w, 1); !st.Accepted() || st.Record.AcceptedBy != "ws" || !strings.HasPrefix(st.Record.Why, "checks met (round 1)") {
		t.Errorf("step 1 = %+v", st.Record)
	}
	// The step after has its phase kept from when it was reached.
	if _, st, _, p, kept, ok := w.machineStep("cache"); !ok || st.N != 2 || kept == 0 {
		t.Errorf("step %d = %+v (kept %d, %v)", st.N, p, kept, ok)
	}
}

// What a kind decides, it decides in the write that keeps its phase: an
// answer isn't lost to whatever else is moving the step at that moment.
func TestAdvance_AnEventIsntLostToAnothers(t *testing.T) {
	w, _, _ := atWait(t, "   - on: you\n   - check: `test -f released` passes\n")
	os.WriteFile(filepath.Join(w.Root(), "released"), nil, 0o644)
	task := mustLoad(t, w, "cache").Asking().N

	// Others moving its phase, as fast as they can, while you answer.
	stop := make(chan struct{})
	var others sync.WaitGroup
	for range 8 {
		others.Add(1)
		go func() {
			defer others.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				w.Missions.AtStep("cache", 2, nil, func(_ *mission.Mission, st mission.StageState) (*mission.StepPhase, error) { //nolint:errcheck // passed meanwhile
					p := *st.Phase()
					p.Since = time.Time{}
					return &p, nil
				})
			}
		}()
	}
	a, err := w.AnswerTask("cache", task, AsYou, "Done: tagged v2")
	close(stop)
	others.Wait()
	if err != nil || a.Next != "started step 3: c1 in frontend/two" {
		t.Fatalf("answering while others moved it: %+v, %v", a, err)
	}
	if st := stepOf(t, w, 2); !st.Accepted() || st.Record.AcceptedBy != "you" {
		t.Errorf("step 2 = %+v", st.Record)
	}
}

// A step that couldn't be passed, with nobody there to be told, says so
// in the mission's log and the workspace's; one the mission had only
// moved on from is no failure.
func TestStepFailed_SaysSo(t *testing.T) {
	w, _, _ := atWait(t, "   - on: you\n")
	if said := w.stepFailed("cache", 2, "pass", errStepMoved); said != "" {
		t.Errorf("moved on: said %q", said)
	}
	if said := w.stepFailed("cache", 2, "pass", nil); said != "" {
		t.Errorf("no error: said %q", said)
	}
	said := w.stepFailed("cache", 2, "pass", errors.New("its plan can't be read"))
	if said != "could not pass step 2: its plan can't be read" {
		t.Fatalf("said %q", said)
	}
	events, _ := w.Missions.ReadLog("cache", 5)
	if len(events) == 0 || events[len(events)-1].Text != said || events[len(events)-1].Crew != "ws" {
		t.Errorf("the mission's log ends %+v", events)
	}
	if b, _ := os.ReadFile(filepath.Join(w.Root(), ".ws", "exec.log")); !strings.Contains(string(b), said) {
		t.Errorf("the workspace's log doesn't say it")
	}
}

// A daemon starting again: steps reached before phases were kept have
// the phase their kind adopts kept from then, and what went with the
// daemon before is recovered from.
func TestRestarted(t *testing.T) {
	// A Work step its crew were put on by hand, never reached by ws: its
	// phase is kept from the write that put them there, and a daemon
	// starting leaves it where it is.
	w, _, _ := workFixture(t, "")
	was := phaseOf(t, w, 1)
	if was.Name != mission.CrewStepWorking || was.Yield.Who != "c1" {
		t.Fatalf("crew put on it by hand = %+v", was)
	}
	at(t, w, 1, mission.CrewStepWorking)
	w.Restarted()
	if p := phaseOf(t, w, 1); p.Epoch != was.Epoch {
		t.Errorf("a daemon starting = %+v, was %+v", p, was)
	}
	// One reached before phases were kept, and not written since, is
	// adopted as the daemon starts.
	if err := w.Missions.AtStep("cache", 1, nil, func(m *mission.Mission, _ mission.StageState) (*mission.StepPhase, error) {
		m.Stages[0].Phase = nil
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if stepOf(t, w, 1).Phase() != nil {
		t.Fatal("couldn't make a step with no phase kept")
	}
	w.Restarted()
	if p := phaseOf(t, w, 1); p.Name != mission.CrewStepWorking || p.Epoch != 1 {
		t.Errorf("adopted as the daemon started = %+v", p)
	}

	// A look begun as you marked a Wait done went with the daemon before:
	// it's made again, and what it finds passes the step for you.
	w, _, _ = atWait(t, "   - on: you\n   - check: `test -f released` passes\n")
	lost := mission.StepPhase{Name: mission.WaitConfirming, Yield: mission.Yield{Kind: mission.YieldBusy, Who: "ws", Until: time.Now().Add(time.Hour)}, By: "you", Text: "Done"}
	if err := w.Missions.AtStep("cache", 2, nil, func(*mission.Mission, mission.StageState) (*mission.StepPhase, error) { return &lost, nil }); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(w.Root(), "released"), nil, 0o644)
	w.Restarted()
	if st := stepOf(t, w, 2); !st.Accepted() || st.Record.AcceptedBy != "you" {
		t.Errorf("step 2 = %+v", st.Record)
	}

	// Parked, or to brief, a mission's step is told nothing.
	w, _, _ = atWait(t, "   - on: you\n")
	if _, err := w.Missions.Update("cache", func(m *mission.Mission) error { m.State = mission.Parked; return nil }); err != nil {
		t.Fatal(err)
	}
	parked := phaseOf(t, w, 2)
	w.Restarted()
	if p := phaseOf(t, w, 2); p.Epoch != parked.Epoch {
		t.Errorf("a parked mission's step = %+v", p)
	}
}

// A pull request ws opened, of which GitHub has said nothing yet, is being
// asked after; once GitHub's said it needs neither a review nor checks,
// it's ready to merge, though what's seen of it reads the same.
func TestAdvance_APullRequestThatNeedsNothingIsReady(t *testing.T) {
	w, _, _ := prFixture(t)
	// As ws leaves it having opened one: seen with its number alone, and
	// the step told it's opened.
	opening := mission.StepPhase{Name: mission.PRStepOpening, Yield: mission.Yield{Kind: mission.YieldBusy, Who: "ws"}}
	if err := w.Missions.AtStep("cache", 1, []string{"frontend/one"}, func(*mission.Mission, mission.StageState) (*mission.StepPhase, error) { return &opening, nil }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.Missions.SeePR("cache", "frontend/one", mission.SeenPR{Number: 5}); err != nil {
		t.Fatal(err)
	}
	w.tell("cache", mission.StepEvent{Kind: mission.StepPROpened}, AsWS)
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepAsking || p.Yield.Kind != mission.YieldBusy {
		t.Fatalf("opened, and GitHub not asked = %+v", p)
	}
	watchPR(t, w, github.PR{State: "OPEN"})
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepReady || p.Yield.Kind != mission.YieldDo {
		t.Errorf("asked, and it needs nothing = %+v", p)
	}
	at(t, w, 1, mission.PRStepReady)
}

// The orchestrator is marked as looking from when it's asked for, not
// from when the daemon takes its job: between the two the mission would
// read as yours, or nobody's. One the daemon never takes is nobody's
// again within a minute.
func TestNotify_MarksTheOrchestratorAsItsAskedFor(t *testing.T) {
	w, _, _ := workFixture(t, "")
	asked := 0
	w.opts.Jobs = JobsOf(func(job.Job) { asked++ }, job.Orchestrate) // a daemon that hasn't taken it yet
	before := time.Now()
	if !w.Notify("cache", mission.OrchestratorEvent{Trigger: "pr"}) || asked != 1 {
		t.Fatalf("asked for %d times", asked)
	}
	r := mustLoad(t, w, "cache").Orchestrating
	if r == nil || r.For != "a change to a PR" || r.Until.Before(before.Add(30*time.Second)) || r.Until.After(time.Now().Add(orchestrateWithin)) {
		t.Fatalf("asked for, marked %+v", r)
	}
	// With the orchestrator off, nothing's marked.
	off := false
	w.Config().Orchestrator.Enabled = &off
	w.Missions.Update("cache", func(m *mission.Mission) error { m.Orchestrating = nil; return nil })
	if w.Notify("cache", mission.OrchestratorEvent{Trigger: "pr"}) || mustLoad(t, w, "cache").Orchestrating != nil {
		t.Errorf("off, and marked")
	}
}

// An orchestrator asked for that no daemon took (the command that asked
// couldn't reach one) is taken up as time passes: its event was marked
// looked at as it was asked for, and would never be sent again.
func TestTakeMissed(t *testing.T) {
	w, _, _ := workFixture(t, "")
	var asked []job.Job
	w.opts.Jobs = JobsOf(func(j job.Job) { asked = append(asked, j) }, job.Orchestrate)
	at := time.Now()
	w.opts.Now = func() time.Time { return at }
	w.Notify("cache", mission.OrchestratorEvent{Trigger: "pr"})
	if got := w.TakeMissed(); len(got) != 0 || len(asked) != 1 {
		t.Fatalf("within its minute: taken %v, asked %d", got, len(asked))
	}
	at = at.Add(orchestrateWithin + time.Second)
	if got := w.TakeMissed(); !slices.Equal(got, []string{"cache"}) || len(asked) != 2 || asked[1].Why != "restarted" {
		t.Fatalf("past its minute: taken %v, asked %+v", got, asked)
	}
	// One a daemon took is marked for as long as a run may be, from when
	// it starts: that isn't one that was missed.
	run, _ := w.Missions.StartOrchestrating("cache", "c1 (done)", time.Hour)
	at = at.Add(2 * time.Hour)
	if got := w.TakeMissed(); len(got) != 0 {
		t.Errorf("a run a daemon took, taken again: %v", got)
	}
	if err := w.Missions.OrchestratingFrom("cache", run.Since, time.Minute); err != nil {
		t.Fatal(err)
	}
	if r := mustLoad(t, w, "cache").Orchestrating; r == nil || time.Until(r.Until) > time.Minute || time.Until(r.Until) < 50*time.Second {
		t.Errorf("its time from when it starts = %+v", r)
	}
}
