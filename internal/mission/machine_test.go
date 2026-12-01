package mission

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// machineKeepsTheRule checks a case's mission read as a machine: its
// route is on the route, and each thing wrong with it says what and where.
func machineKeepsTheRule(t *testing.T, name string, s Snapshot) {
	t.Helper()
	m := MachineOf(s)
	if !OnRoute(m.Route.Path) {
		t.Errorf("%s: its route is at %q, which isn't on the route", name, m.Route.Path)
	}
	for _, p := range m.Problems {
		if p.Kind == "" || p.Path == "" || p.Text == "" {
			t.Errorf("%s: a problem with nothing said: %+v", name, p)
		}
	}
	adoptedAgrees(t, name, s)
}

// adoptedAgrees checks that the phase a step's kind would adopt, for a
// mission at a step of a plan that's begun, puts it in the court its
// headline does: what a step keeps and what's shown of it are worked out
// apart, and every situation the court's tests know is held to their
// agreeing.
func adoptedAgrees(t *testing.T, name string, s Snapshot) {
	t.Helper()
	if s.M.Plan == nil || s.State == Parked || s.State == Archived || s.State.Ended() || s.State == Briefing {
		return
	}
	states, _ := s.M.StageProgress(s.Brief)
	st, ok := CurrentStage(states)
	if !ok || st.Step == nil || st.Record == nil || st.Record.Phase != nil {
		return
	}
	kind, ok := KindFor(st)
	if !ok {
		t.Errorf("%s: step %d (%s) isn't a machine", name, st.N, st.Step.Type)
		return
	}
	p := kind.Adopt(StepCtx{M: s.M, Step: st, Now: s.now(), Capsules: st.CapsulesIn(s.M)})
	if p.Name == "" || p.Yield.Kind == "" {
		t.Errorf("%s: step %d adopted with no phase or yield: %+v", name, st.N, p)
	}
	p.Epoch = 1
	r := recordFor(s.M, s.M.Plan.Stages(), st.Stage)
	r.Phase = &p
	defer func() { r.Phase = nil }()
	mc := MachineOf(s)
	for _, pr := range mc.Problems {
		if pr.Kind == ProblemDrift {
			t.Errorf("%s: %s (lead headline: %s)", name, pr.Text, Resolve(s)[0].Text)
		}
	}
	// Kept as an agent's or ws's turn, the step's own headline, where it
	// has one, is in the agents' court too. (What's reported at runtime
	// lets these be: a turn that's just ended reads so for a moment.)
	if k := p.Yield.Kind; k == YieldAgent || k == YieldBusy {
		for _, h := range s.Headlines() {
			if n, ok := StepOfPath(h.Path); ok && n == st.N && h.Court != CourtAgent && !strings.HasSuffix(h.Path, "/queued") {
				t.Errorf("%s: step %d is kept as %s (%s), and its headline %s is in court %q: %s", name, st.N, p.Name, k, h.Kind, h.Court, h.Text)
			}
		}
		// Nor do the crew whose step it is wait on you: a step crew do,
		// or an Open Pull Request step with crew in its capsules, is
		// where they're shown to be.
		theirs := func(c Crew) bool {
			switch st.Step.Type {
			case StepWork, StepVerify:
				return !st.Held()
			case StepOpenPR:
				return slices.Contains(st.CapsulesIn(s.M), c.Capsule)
			}
			return false
		}
		for _, c := range s.M.Crew {
			if c.Role != "" || !theirs(c) {
				continue
			}
			for _, h := range s.Headlines() {
				if h.Path == crewPath(c.ID) && h.Court == CourtYou {
					t.Errorf("%s: step %d is kept as %s (%s), and its crew %s wait on you (%s): %s", name, st.N, p.Name, k, c.ID, h.Kind, h.Text)
				}
			}
		}
	}
}

const machinePlan = "## Z\n- Done.\n## Stops early\n- None.\n## Steps\n1. Work: find it.\n   - in: `api`\n2. Decide: is it the cause?\n3. Work: fix it.\n   - in: `api`\n"

func machineSnap(t *testing.T, now time.Time, edit func(s *Snapshot)) Snapshot {
	t.Helper()
	plan, err := ParsePlan(machinePlan, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := Snapshot{M: &Mission{Slug: "s", Title: "T", Plan: plan, Capsules: []Capsule{{Repo: "api", Name: "fix"}}}, State: Active, Now: now}
	if edit != nil {
		edit(&s)
	}
	return s
}

func problemKinds(m Machine) []string {
	var out []string
	for _, p := range m.Problems {
		out = append(out, p.Kind)
	}
	return out
}

func TestMachineOf(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	started := []StageRecord{{Text: "find it.", N: 1, Of: 3, Crew: []string{"c1"}, Started: ago(time.Hour)}}
	passed := []StageRecord{{Text: "find it.", N: 1, Of: 3, Crew: []string{"c1"}, Started: ago(2 * time.Hour), Accepted: ago(time.Hour)}}

	cases := []struct {
		name     string
		edit     func(s *Snapshot)
		route    string    // the route's path
		yield    YieldKind // how the route waits
		step     int
		problems []string
		says     string // in the first problem's text
		beside   []string
	}{
		{name: "crew at work hold the step", edit: func(s *Snapshot) {
			s.M.Stages = started
			s.M.Crew = []Crew{{ID: "c1", Capsule: "api/fix", Started: now.Add(-time.Hour), Activity: ActivityWorking, ActivityAt: ago(time.Second)}}
		}, route: "route/step:1/crew", yield: YieldAgent, step: 1},
		{name: "crew asking hold the step, in your court", edit: func(s *Snapshot) {
			s.M.Stages = started
			s.M.Crew = []Crew{{ID: "c1", Capsule: "api/fix", Started: now.Add(-time.Hour), Status: CrewAsking, Note: "which key?", StatusAt: ago(time.Minute)}}
		}, route: "route/step:1/crew", yield: YieldAsk, step: 1},
		{name: "a question of yours holds the route", edit: func(s *Snapshot) {
			s.M.Stages = started
			s.M.Crew = []Crew{{ID: "c1", Started: now.Add(-time.Hour), Ended: ago(time.Minute)}}
			s.M.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskAnswer, Text: "Retry, or leave it?", By: "orchestrator", At: now}}
		}, route: "route/step:1/crew", yield: YieldAsk, step: 1},
		{name: "a step's own task is the route", edit: func(s *Snapshot) {
			s.M.Stages = passed
			s.M.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskAnswer, Step: 2, Text: "Is it the cause?", By: "ws", At: now}}
		}, route: "route/step:2/answer", yield: YieldAsk, step: 2},
		{name: "ws moving on is the route, and busy", edit: func(s *Snapshot) {
			s.M.Stages = passed
			s.M.Moving = &Moving{Step: 1, Since: now.Add(-time.Second)}
		}, route: "route/passing", yield: YieldBusy, step: 2},
		{name: "nobody on a crew step", edit: func(s *Snapshot) {
			s.M.Stages = started
			s.M.Crew = []Crew{{ID: "c1", Started: now.Add(-time.Hour), Ended: ago(time.Minute)}}
		}, route: "route/stalled", yield: YieldAsk, step: 1, problems: []string{ProblemNobody}, says: "Nobody's on step 1"},
		{name: "nobody on a crew step, behind a document's replies", edit: func(s *Snapshot) {
			s.M.Stages = started
			s.M.Crew = []Crew{{ID: "c1", Started: now.Add(-time.Hour), Ended: ago(time.Minute)}}
			s.Threads.Replies = []DocReplies{{Doc: "a1", Name: "findings.md", Waiting: 1, Threads: []string{"t1"}}}
		}, route: "route/stalled", yield: YieldAsk, step: 1, problems: []string{ProblemNobody}, says: "behind replies", beside: []string{"doc:a1"}},
		{name: "a step of yours, behind a conversation's proposal", edit: func(s *Snapshot) {
			s.M.Stages = passed
			s.Threads.Proposed = []TalkProposed{{ID: "t4", Kinds: []string{"decision"}}}
		}, route: "route/step:2/yours", yield: YieldAsk, step: 2, problems: []string{ProblemMasked}, says: "Step 2 is yours", beside: []string{"talk:t4"}},
		{name: "the orchestrator's mark left past its time", edit: func(s *Snapshot) {
			s.M.Stages = started
			s.M.Crew = []Crew{{ID: "c1", Capsule: "api/fix", Started: now.Add(-time.Hour), Activity: ActivityWorking, ActivityAt: ago(time.Second)}}
			s.M.Orchestrating = &OrchestratorRun{For: "c1 (done)", Since: now.Add(-time.Hour), Until: now.Add(-30 * time.Minute)}
		}, route: "route/step:1/crew", yield: YieldAgent, step: 1, problems: []string{ProblemOverdue}, says: "the orchestrator's run"},
		{name: "a moving mark that's stood too long", edit: func(s *Snapshot) {
			s.M.Stages = passed
			s.M.Moving = &Moving{Step: 1, Since: now.Add(-time.Hour)}
		}, route: "route/passing", yield: YieldBusy, step: 2, problems: []string{ProblemStale}, says: "moving on from step 1"},
		{name: "parked, with crew still asking", edit: func(s *Snapshot) {
			s.State, s.M.State = Parked, Parked
			s.M.Stages = started
			s.M.Crew = []Crew{{ID: "c1", Started: now.Add(-time.Hour), Status: CrewAsking, Note: "which key?", StatusAt: ago(time.Minute)}}
		}, route: "route/parked", yield: YieldRest, step: 1, beside: []string{"crew:c1"}},
	}
	for _, c := range cases {
		s := machineSnap(t, now, c.edit)
		yieldsKeepTheRule(t, c.name, s)
		machineKeepsTheRule(t, c.name, s)
		m := MachineOf(s)
		if m.Route.Path != c.route || m.Route.Yield.Kind != c.yield || m.Step != c.step {
			t.Errorf("%s: route %s (%s) at step %d; want %s (%s) at step %d", c.name, m.Route.Path, m.Route.Yield.Kind, m.Step, c.route, c.yield, c.step)
		}
		if got := problemKinds(m); !slices.Equal(got, c.problems) {
			t.Errorf("%s: problems %v, want %v (%+v)", c.name, got, c.problems, m.Problems)
		} else if c.says != "" && !strings.Contains(m.Problems[0].Text, c.says) {
			t.Errorf("%s: problem says %q, want it to say %q", c.name, m.Problems[0].Text, c.says)
		}
		var beside []string
		for _, p := range m.Beside {
			beside = append(beside, p.Path)
		}
		if c.beside != nil && !slices.Equal(beside, c.beside) {
			t.Errorf("%s: beside %v, want %v", c.name, beside, c.beside)
		}
	}
}

// A step whose kind is a machine keeps its phase, and the mission read as
// a machine says it, and where it and what the headlines come to
// disagree.
func TestMachineOf_KeptPhase(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	at := func(params string, p *StepPhase, edit func(s *Snapshot)) Snapshot {
		m, st := waitAt(t, params)
		m.Stages = []StageRecord{
			{Text: m.Plan.Steps[0].Text, N: 1, Of: 3, Accepted: ago(26 * time.Hour)},
			{Text: st.Text, N: 2, Of: 3, Watch: &Watch{Since: now.Add(-25 * time.Hour)}, Phase: p},
		}
		s := Snapshot{M: m, State: Active, Now: now}
		if edit != nil {
			edit(&s)
		}
		return s
	}
	waiting := &StepPhase{Name: WaitWaiting, Yield: outsideYield("the platform team"), Epoch: 1, Since: now.Add(-25 * time.Hour)}
	happened := &StepPhase{Name: WaitHappened, Yield: askYou, Epoch: 2, Since: now.Add(-25 * time.Hour)}

	// With no phase kept, a wait that's stood a day reads as yours, as it
	// did; kept, it's yours once its kind has said so.
	for _, c := range []struct {
		name  string
		p     *StepPhase
		court Court
	}{{"none kept", nil, CourtYou}, {"kept as waiting", waiting, CourtOutside}, {"kept as happened", happened, CourtYou}} {
		s := at(waitNobody, c.p, nil)
		yieldsKeepTheRule(t, c.name, s)
		m := MachineOf(s)
		if h := Resolve(s)[0]; h.Court != c.court || m.Route.Path == "" {
			t.Errorf("%s: reads as %s (%s)", c.name, h.Court, h.Text)
		}
		if (m.Kept == nil) != (c.p == nil) || len(m.Problems) != 0 {
			t.Errorf("%s: kept %+v, problems %+v", c.name, m.Kept, m.Problems)
		}
	}

	// Kept as outside, and asked of you at the step: they disagree.
	m := MachineOf(at(waitNobody, waiting, func(s *Snapshot) {
		s.M.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskDo, Step: 2, Text: "Deploy it.", By: "ws", At: now}}
	}))
	if got := problemKinds(m); !slices.Equal(got, []string{ProblemDrift}) || !strings.Contains(m.Problems[0].Text, "kept as waiting (outside), and reads as to-do (do)") {
		t.Errorf("asked at a step kept as outside: %+v", m.Problems)
	}

	// A look ws began and never finished: its phase is past its time.
	lost := &StepPhase{Name: WaitConfirming, Yield: busyYield(now.Add(-time.Hour)), Epoch: 2, Since: now.Add(-2 * time.Hour), By: "you", Text: "Done"}
	m = MachineOf(at(waitOnYouCheck, lost, func(s *Snapshot) {
		s.M.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskDo, Step: 2, Text: "Tag it.", By: "ws", At: now}}
	}))
	if got := problemKinds(m); !slices.Equal(got, []string{ProblemOverdue}) || m.Problems[0].Path != "route/step:2/confirming" {
		t.Errorf("a look that never came back: %+v", m.Problems)
	}
}
