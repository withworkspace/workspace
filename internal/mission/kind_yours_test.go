package mission

import (
	"slices"
	"strings"
	"testing"
)

// yoursAt is a mission at step 2 of a plan, the step given (a Review, a
// Decide or a Land), and that step.
func yoursAt(t *testing.T, step string) (*Mission, StageState) {
	t.Helper()
	plan, err := ParsePlan("## Z\n- Done.\n## Stops early\n- None.\n## Steps\n"+
		"1. Work: Find it.\n   - in: `api`\n2. "+step+"\n3. Work: Fix it.\n   - in: `api`\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mission{Slug: "s", Title: "T", Plan: plan}
	states, _ := m.StageProgress("")
	return m, states[1]
}

const (
	stepReview = "Review: The findings."
	stepDecide = "Decide: Is it the cause?\n   - from: the options in `mission:findings.md`"
	stepLand   = "Land\n   - in: `records`"
)

// A step that's yours asks you as the mission reaches it, by its kind.
func TestYoursKind_Enter(t *testing.T) {
	for _, c := range []struct {
		name, step string
		yield      YieldKind
		verb       string
		options    []string
		asks, said string
	}{
		{"review", stepReview, YieldLook, TaskReview, []string{CheckInGoOn, CheckInNotYet},
			"Step 1 is done. Step 2 is yours to review: The findings. Review api/fix: approving passes the step.", "step 2 waits for the user's review"},
		{"decide", stepDecide, YieldAsk, TaskAnswer, []string{CheckInNotYet},
			"Step 2 is yours to decide: Is it the cause? Options: the options in `mission:findings.md`. Your answer passes the step.", "step 2 waits for the user's decision"},
		{"land", stepLand, YieldDo, TaskLand, []string{CheckInGoOn, CheckInNotYet},
			"Step 2 is yours: land records/adr (Land on the capsule, or ws land). Passes once landed; go on if landed some other way.", "step 2 waits for the user to land"},
	} {
		m, st := yoursAt(t, c.step)
		next := yoursKind{}.Enter(StepCtx{M: m, Step: st, Done: "Step 1 is done. ", Look: " Review api/fix: approving passes the step.", Capsule: "records/adr"})
		if p := next.Phase; p == nil || p.Name != YoursAsked || p.Yield.Kind != c.yield || next.Exit != nil || next.Said != c.said {
			t.Errorf("%s: begins in %+v, saying %q", c.name, p, next.Said)
		}
		if len(next.Effects) != 1 {
			t.Fatalf("%s: effects %+v", c.name, next.Effects)
		}
		ask := next.Effects[0]
		if ask.Kind != EffectAsk || ask.Verb != c.verb || !slices.Equal(ask.Options, c.options) || !strings.Contains(ask.Text, c.asks) {
			t.Errorf("%s: asks %+v, want %s saying %q", c.name, ask, c.verb, c.asks)
		}
	}
	// A Land with no capsule of the mission's there still says what to land.
	m, st := yoursAt(t, stepLand)
	if next := (yoursKind{}).Enter(StepCtx{M: m, Step: st}); !strings.Contains(next.Effects[0].Text, "land the mission's capsule") {
		t.Errorf("a Land with no capsule asks %q", next.Effects[0].Text)
	}
}

// What you say at a step of yours: going on passes it, a Decide's answer
// is the decision, and anything else stays yours, for the orchestrator.
func TestYoursKind_On(t *testing.T) {
	task := &Task{N: 4, Kind: TaskYours, Verb: TaskReview, Step: 2, Text: "Step 2 is yours\nto review.", By: "ws"}
	cases := []struct {
		name, step string
		off        bool // the orchestrator's off
		e          StepEvent
		effects    []string
		keep       bool   // its task stays open
		by, why    string // its exit; "" none
		plain      bool
		said       string
	}{
		{name: "going on passes a review", step: stepReview, e: StepEvent{Kind: StepAnswered, By: "you", Text: "go on", Task: task},
			effects: []string{EffectAnswered}, by: "you", why: "the user went on"},
		{name: "not yet leaves it yours", step: stepReview, e: StepEvent{Kind: StepAnswered, By: "you", Text: "Not yet", Task: task},
			effects: []string{EffectAnswered}, keep: true, said: "step 2 stays yours"},
		{name: "what's to change is the orchestrator's, the step still yours", step: stepReview, e: StepEvent{Kind: StepAnswered, By: "you", Text: "The second finding is wrong", Task: task},
			effects: []string{EffectDecide, EffectAnswered, EffectWake}, keep: true, said: "passed to the orchestrator; step 2 stays yours"},
		{name: "with the orchestrator off, it's yours to act on", step: stepReview, off: true, e: StepEvent{Kind: StepAnswered, By: "you", Text: "The second finding is wrong", Task: task},
			effects: []string{EffectDecide, EffectAnswered}, keep: true, said: "orchestrator is off ([orchestrator] enabled = false): act on the answer yourself"},
		{name: "a decision's answer passes it", step: stepDecide, e: StepEvent{Kind: StepAnswered, By: "you", Text: "Yes:\nthe cache", Task: task},
			effects: []string{EffectDecide, EffectAnswered}, by: "you", why: "decided: Yes: the cache"},
		{name: "go on is an answer to a decision", step: stepDecide, e: StepEvent{Kind: StepAnswered, By: "you", Text: "Go on", Task: task},
			effects: []string{EffectDecide, EffectAnswered}, by: "you", why: "decided: Go on"},
		{name: "not yet leaves a decision yours", step: stepDecide, e: StepEvent{Kind: StepAnswered, By: "you", Text: "not yet", Task: task},
			effects: []string{EffectAnswered}, keep: true, said: "step 2 stays yours"},
		{name: "going on passes a Land landed some other way", step: stepLand, e: StepEvent{Kind: StepAnswered, By: "you", Text: "Go on", Task: task},
			effects: []string{EffectAnswered}, by: "you", why: "the user went on"},
		{name: "its capsule landing passes a Land, whatever's open", step: stepLand, e: StepEvent{Kind: StepLanded, Text: "records/adr"},
			by: "you", why: "records/adr landed", plain: true},
		{name: "a capsule landing isn't a review's to pass on", step: stepReview, e: StepEvent{Kind: StepLanded, Text: "records/adr"}},
		{name: "accepted, as your review approving what it looks at does", step: stepReview, e: StepEvent{Kind: StepAccepted, By: "you", Text: "your review approved api/fix"},
			by: "you", why: "your review approved api/fix"},
	}
	for _, c := range cases {
		m, st := yoursAt(t, c.step)
		next := yoursKind{}.On(StepCtx{M: m, Step: st, OrchestratorOn: !c.off}, yoursPhase(st), c.e)
		if next.Phase != nil {
			t.Errorf("%s: went to %+v: a step of yours has the one phase", c.name, next.Phase)
		}
		if got := effectKinds(next.Effects); !slices.Equal(got, c.effects) {
			t.Errorf("%s: effects %v, want %v", c.name, got, c.effects)
		}
		for _, f := range next.Effects {
			switch f.Kind {
			case EffectAnswered:
				if f.Task != 4 || f.Keep != c.keep || f.Text != c.e.Text {
					t.Errorf("%s: its task answered as %+v, want task 4, kept %v", c.name, f, c.keep)
				}
			case EffectDecide:
				if f.Text != c.e.Text || f.Asked == nil || f.Asked.By != "ws" || f.Asked.Text != "Step 2 is yours to review." {
					t.Errorf("%s: decision %+v, asked %+v", c.name, f, f.Asked)
				}
			}
		}
		switch x := next.Exit; {
		case c.by == "" && x != nil:
			t.Errorf("%s: passed (%+v), want it not to be", c.name, x)
		case c.by != "" && (x == nil || x.By != c.by || x.Why != c.why || x.Plain != c.plain || x.Settled != ""):
			t.Errorf("%s: exit %+v, want by %s, %q", c.name, x, c.by, c.why)
		}
		if next.Said != c.said {
			t.Errorf("%s: said %q, want %q", c.name, next.Said, c.said)
		}
	}
}
