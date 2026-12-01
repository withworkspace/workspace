package mission

import (
	"errors"
	"testing"
	"time"
)

// keptPhase is the phase the mission's record keeps for step n.
func keptPhase(t *testing.T, s Store, slug string, n int) StepPhase {
	t.Helper()
	m, err := s.Load(slug)
	if err != nil {
		t.Fatal(err)
	}
	states, _ := m.StageProgress("")
	p := states[n-1].Phase()
	if p == nil {
		t.Fatalf("step %d keeps no phase", n)
	}
	return *p
}

// A step that rests on its record is kept where the record puts it in
// every write of it, whoever writes; one in the middle of something
// stays; and the write in which its kind says where it is isn't
// second-guessed.
func TestStore_RestsAStepInEveryWrite(t *testing.T) {
	s := owned(t)
	m, _ := s.Create("Cache")
	slug := m.Slug
	if err := s.WritePlan(slug, checkedPlan); err != nil {
		t.Fatal(err)
	}
	keep := func(p StepPhase) {
		t.Helper()
		if err := s.AtStep(slug, 1, nil, func(*Mission, StageState) (*StepPhase, error) { return &p, nil }); err != nil {
			t.Fatal(err)
		}
	}
	// Before a phase is kept, nothing's rested: a step reached before
	// phases were kept is adopted at what next happens at it.
	s.StartCrew(slug, "shell", "")
	if got, _ := s.Load(slug); len(got.Stages) > 0 && got.Stages[0].Phase != nil {
		t.Fatalf("a phase kept with none given: %+v", got.Stages[0].Phase)
	}

	// Its kind says it's idle, though crew are on it: kept as said.
	keep(crewPhase(CrewStepIdle, "", time.Time{}))
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepIdle || p.Epoch != 1 {
		t.Fatalf("as its kind said = %+v", p)
	}
	// Any write after puts it where its record does: crew on it.
	s.AppendLog(slug, Event{Kind: EventNote, Text: "a note"}) // not a write of its record
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepIdle {
		t.Errorf("after a note in its log = %+v", p)
	}
	s.CrewHook(slug, "c1", Hook{Prompted: true})
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepWorking || p.Yield.Who != "c1" || p.Epoch != 2 || p.Since.IsZero() {
		t.Fatalf("after crew's own hook = %+v", p)
	}
	// A write that changes nothing it rests on leaves it, and its epoch.
	s.CrewHook(slug, "c1", Hook{Activity: ActivityWorking})
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepWorking || p.Epoch != 2 {
		t.Errorf("after another hook = %+v", p)
	}
	// Their turn over with a question, and nothing said of it: they wait
	// on you, and so does the step. At work again, it's theirs.
	s.CrewHook(slug, "c1", Hook{Activity: ActivityWaiting, Reply: "Which key?"})
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepNeedsYou || p.Yield.Kind != YieldAsk || p.Epoch != 3 {
		t.Errorf("its crew waiting on you = %+v", p)
	}
	s.CrewHook(slug, "c1", Hook{Prompted: true})
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepWorking || p.Epoch != 4 {
		t.Errorf("its crew at work again = %+v", p)
	}
	// Their session over: nobody's on it. Something asked at it: yours.
	s.EndCrew(slug, "c1", "exit 0")
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepIdle || p.Epoch != 5 {
		t.Errorf("their session over = %+v", p)
	}
	if _, err := s.AskAtStep(slug, TaskChecks, "Pass it?", 1, ChecksPass); err != nil {
		t.Fatal(err)
	}
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepYours || p.Epoch != 6 {
		t.Errorf("asked at it = %+v", p)
	}

	// In the middle of something, it stays, whatever's written.
	keep(crewPhase(CrewStepSettling, "c1", time.Time{}))
	s.StartCrew(slug, "shell", "")
	s.Ask(slug, "Retry?", "orchestrator")
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepSettling || p.Epoch != 7 {
		t.Errorf("while it waits on its crew's turn = %+v", p)
	}

	// A step the mission isn't at is nobody's to move.
	err := s.AtStep(slug, 2, nil, func(*Mission, StageState) (*StepPhase, error) { return &StepPhase{Name: "x"}, nil })
	if !errors.Is(err, ErrStageMoved) {
		t.Errorf("a phase for a step it isn't at: %v", err)
	}
	// What its kind decides against is left as it was.
	refused := errors.New("no")
	if err := s.AtStep(slug, 1, nil, func(*Mission, StageState) (*StepPhase, error) { return nil, refused }); !errors.Is(err, refused) {
		t.Errorf("a decision that errs: %v", err)
	}
	if p := keptPhase(t, s, slug, 1); p.Name != CrewStepSettling || p.Epoch != 7 {
		t.Errorf("after a decision that erred = %+v", p)
	}
}

// The capsules a step's work is in: each run's, what ws found as it was
// reached, or the mission's that it names.
func TestStageState_CapsulesIn(t *testing.T) {
	m, st := yoursAt(t, "Open Pull Request\n   - in: `api`")
	m.Capsules = []Capsule{{Repo: "api", Name: "fix"}, {Repo: "web", Name: "fix"}}
	if got := st.CapsulesIn(m); len(got) != 1 || got[0] != "api/fix" {
		t.Errorf("named by its repo: %v", got)
	}
	st.Record = &StageRecord{In: []string{"api/other"}}
	if got := st.CapsulesIn(m); len(got) != 1 || got[0] != "api/other" {
		t.Errorf("as ws found them: %v", got)
	}
	st.Record = &StageRecord{Instances: []StepInstance{{Repo: "api", Capsule: "api/fix"}, {Repo: "web"}}}
	if got := st.CapsulesIn(m); len(got) != 1 || got[0] != "api/fix" {
		t.Errorf("each run's: %v", got)
	}
	one, lone := yoursAt(t, "Open Pull Request")
	one.Capsules = []Capsule{{Repo: "api", Name: "fix"}}
	if got := lone.CapsulesIn(one); len(got) != 1 || got[0] != "api/fix" {
		t.Errorf("its only capsule: %v", got)
	}
}

// A step that's begun with no phase kept (crew started on it by hand, or
// it was reached before phases were kept) is adopted by its kind in the
// next write of the mission's record.
func TestStore_AdoptsAStepThatsBegun(t *testing.T) {
	s := owned(t)
	m, _ := s.Create("Cache")
	if err := s.WritePlan(m.Slug, checkedPlan); err != nil {
		t.Fatal(err)
	}
	s.StartCrew(m.Slug, "shell", "")
	if _, err := s.JoinStage(m.Slug, "c1", 1); err != nil {
		t.Fatal(err)
	}
	if p := keptPhase(t, s, m.Slug, 1); p.Name != CrewStepWorking || p.Yield.Who != "c1" || p.Epoch != 1 || p.Since.IsZero() {
		t.Errorf("crew joined it = %+v", p)
	}
}
