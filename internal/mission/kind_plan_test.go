package mission

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The planner's step, by what happens at it.
func TestPlanKind(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m, st := yoursAt(t, "Plan: The fix.")
	c := StepCtx{M: m, Step: st, Now: now, Done: "Step 1 is done. ", OrchestratorOn: true}

	next := planKind{}.Enter(c)
	p := next.Phase
	if p == nil || p.Name != PlanPlanning || p.Yield.Kind != YieldAgent || p.Yield.Who != "planner" || !p.Yield.Until.Equal(now.Add(plannerWithin)) {
		t.Fatalf("begins in %+v", p)
	}
	if len(next.Effects) != 1 || next.Effects[0].Kind != EffectAskPlanner ||
		!strings.Contains(next.Effects[0].Text, "Step 1 is done. The mission has reached step 2, yours: The fix.") {
		t.Errorf("asks %+v", next.Effects)
	}
	planning := *p
	planning.Epoch = 1
	unwritten := StepPhase{Name: PlanUnwritten, Yield: askYou, Epoch: 2}
	task := &Task{N: 3, Kind: TaskYours, Verb: TaskApprove, Step: 2, Text: "Write the next steps.", By: "ws"}

	cases := []struct {
		name    string
		at      StepPhase
		e       StepEvent
		phase   string // "" stays
		yield   YieldKind
		effects []string
		by, why string
		plain   bool
		said    string
	}{
		{name: "asked", at: planning, e: StepEvent{Kind: StepPlannerAsked, Text: "t1"},
			said: "step 2 is the planner's: asked in t1 to write the next steps, then the mission moves on"},
		{name: "couldn't be asked: you're asked", at: planning, e: StepEvent{Kind: StepPlannerFailed, Text: "no planner"},
			phase: PlanUnwritten, yield: YieldAsk, effects: []string{EffectAsk},
			said: "could not ask the planner at step 2: asking the user to write the next steps"},
		{name: "its turn begins while it's at it", at: planning, e: StepEvent{Kind: StepTurnBegan}},
		{name: "its turn ends with nothing written", at: planning, e: StepEvent{Kind: StepTurnEnded}, phase: PlanUnwritten, yield: YieldAsk},
		{name: "you answer it, and its turn begins again", at: unwritten, e: StepEvent{Kind: StepTurnBegan}, phase: PlanPlanning, yield: YieldAgent},
		{name: "it proposes a revision", at: planning, e: StepEvent{Kind: StepPlanProposed}, phase: PlanProposed, yield: YieldLook},
		{name: "its turn ending leaves a revision proposed", at: StepPhase{Name: PlanProposed, Yield: lookYou, Epoch: 2}, e: StepEvent{Kind: StepTurnEnded}},
		{name: "the plan written passes it", at: planning, e: StepEvent{Kind: StepPlanWritten, Text: "the planner wrote the steps after it"},
			by: "planner", why: "the planner wrote the steps after it", plain: true},
		{name: "going on passes it", at: unwritten, e: StepEvent{Kind: StepAnswered, By: "you", Text: "Go on", Task: task},
			effects: []string{EffectAnswered}, by: "you", why: "the user went on"},
		{name: "not yet puts the question aside", at: unwritten, e: StepEvent{Kind: StepAnswered, By: "you", Text: "Not yet", Task: task},
			effects: []string{EffectAnswered}, said: "step 2 stays yours: write the next steps, then go on"},
		{name: "anything else is the orchestrator's", at: unwritten, e: StepEvent{Kind: StepAnswered, By: "you", Text: "Ask it again", Task: task},
			effects: []string{EffectDecide, EffectAnswered, EffectWake}, said: "passed to the orchestrator; step 2 stays yours"},
		{name: "accepted", at: unwritten, e: StepEvent{Kind: StepAccepted, By: "you", Text: "wrote them myself"}, by: "you", why: "wrote them myself"},
		{name: "time passing leaves a turn, however long", at: planning, e: StepEvent{Kind: StepTick, Now: now.Add(3 * plannerWithin)}},
		{name: "a turn that went with the daemon is over", at: planning, e: StepEvent{Kind: StepRestarted}, phase: PlanUnwritten, yield: YieldAsk},
		{name: "a daemon starting leaves what's yours", at: unwritten, e: StepEvent{Kind: StepRestarted}},
	}
	for _, tc := range cases {
		next := planKind{}.On(c, tc.at, tc.e)
		switch {
		case tc.phase == "" && next.Phase != nil:
			t.Errorf("%s: went to %+v, want it to stay", tc.name, next.Phase)
		case tc.phase != "" && (next.Phase == nil || next.Phase.Name != tc.phase || next.Phase.Yield.Kind != tc.yield):
			t.Errorf("%s: went to %+v, want %s (%s)", tc.name, next.Phase, tc.phase, tc.yield)
		}
		if got := effectKinds(next.Effects); !slices.Equal(got, tc.effects) {
			t.Errorf("%s: effects %v, want %v", tc.name, got, tc.effects)
		}
		switch x := next.Exit; {
		case tc.by == "" && x != nil:
			t.Errorf("%s: passed (%+v), want it not to be", tc.name, x)
		case tc.by != "" && (x == nil || x.By != tc.by || x.Why != tc.why || x.Plain != tc.plain):
			t.Errorf("%s: exit %+v, want by %s, %q", tc.name, x, tc.by, tc.why)
		}
		if next.Said != tc.said {
			t.Errorf("%s: said %q, want %q", tc.name, next.Said, tc.said)
		}
	}

	// You're asked with what was said of the step before, kept from when it
	// was reached.
	failed := planKind{}.On(c, planning, StepEvent{Kind: StepPlannerFailed, Text: "no planner"})
	if ask := failed.Effects[0]; ask.Verb != TaskApprove || ask.Text != "Step 1 is done. Step 2 is the planner's: The fix. Could not ask the planner (no planner): write the next steps in the plan, then go on." {
		t.Errorf("asks %+v", ask)
	}

	// Adopted: the planner at work if its turn's marked, else yours.
	if p := (planKind{}).Adopt(c); p.Name != PlanUnwritten {
		t.Errorf("adopted with nobody at it as %+v", p)
	}
	m.Planning = &PlannerTurn{In: "t1", Since: now.Add(-time.Minute)}
	if p := (planKind{}).Adopt(c); p.Name != PlanPlanning || !p.Since.Equal(now.Add(-time.Minute)) {
		t.Errorf("adopted with the planner at work as %+v", p)
	}
}
