package mission

import (
	"slices"
	"strings"
	"testing"
	"time"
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

// A Land step is ws's from your asking for its capsule to be landed
// until it has, or couldn't be: landing, not yours to land, with the
// mission reading so; then passed, or yours again.
func TestYoursKind_Landing(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m, st := yoursAt(t, stepLand)
	c := StepCtx{M: m, Step: st, Now: now}
	asked := yoursPhase(st)
	next := yoursKind{}.On(c, asked, StepEvent{Kind: StepLandAsked, By: "you", Text: "records/fix"})
	if p := next.Phase; p == nil || p.Name != YoursLanding || p.Yield.Kind != YieldBusy || p.Text != "records/fix" || p.By != "you" || !p.Yield.Until.Equal(now.Add(landWithin)) {
		t.Fatalf("asked to land: %+v", next.Phase)
	}
	landing := *next.Phase
	for _, e := range []StepEvent{{Kind: StepLandAsked, By: "you", Text: "records/fix"}, {Kind: StepTick, Now: now.Add(time.Minute)}} {
		if got := (yoursKind{}).On(c, landing, e); !got.Unhandled() {
			t.Errorf("%s while landing: %+v", e.Kind, got)
		}
	}
	for _, e := range []StepEvent{{Kind: StepLandFailed}, {Kind: StepRestarted}, {Kind: StepTick, Now: now.Add(landWithin + time.Second)}} {
		if got := (yoursKind{}).On(c, landing, e); got.Phase == nil || got.Phase.Name != YoursAsked || got.Phase.Yield.Kind != YieldDo {
			t.Errorf("%s while landing: %+v", e.Kind, got.Phase)
		}
	}
	if got := (yoursKind{}).On(c, landing, StepEvent{Kind: StepLanded, Text: "records/fix"}); got.Exit == nil || got.Exit.By != "you" {
		t.Errorf("landed: %+v", got)
	}
	if got := (yoursKind{}).On(c, asked, StepEvent{Kind: StepLandFailed}); !got.Unhandled() {
		t.Errorf("not landed, when it wasn't landing: %+v", got)
	}
	rm, rst := yoursAt(t, stepReview)
	if got := (yoursKind{}).On(StepCtx{M: rm, Step: rst, Now: now}, yoursPhase(rst), StepEvent{Kind: StepLandAsked, Text: "records/fix"}); !got.Unhandled() {
		t.Errorf("asked to land at a Review: %+v", got)
	}

	// The mission reads as ws's while it lands, and as yours once the
	// landing's past its time.
	started := now.Add(-time.Hour)
	recordFor(m, m.Plan.Stages(), m.Plan.Stages()[0]).Accepted = &started
	r := recordFor(m, m.Plan.Stages(), st.Stage)
	landing.Epoch, landing.Since = 2, now
	r.Started, r.Phase = &started, &landing
	m.Capsules = []Capsule{{Repo: "records", Name: "fix"}}
	m.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskLand, Step: 2, Text: "Step 2 is yours: land records/fix.", By: "ws", At: started}}
	s := Snapshot{M: m, State: Active, Now: now, Direct: []DirectFacts{{Capsule: "records/fix", Branch: "main", Ahead: 1, Approved: true}}}
	hs := Resolve(s)
	if hs[0].Text != "Landing records/fix" || hs[0].Court != CourtAgent || slices.ContainsFunc(hs, func(h Headline) bool { return h.Court == CourtYou }) {
		t.Errorf("while landing it reads %q (%s), with %v", hs[0].Text, hs[0].Court, kindStrings(kindsOf(hs)))
	}
	if mc := MachineOf(s); len(mc.Problems) != 0 {
		t.Errorf("while landing: %+v", mc.Problems)
	}
	s.Now = now.Add(landWithin + time.Minute)
	if h := Resolve(s)[0]; h.Court != CourtYou {
		t.Errorf("past its time it reads %q (%s)", h.Text, h.Court)
	}
}
