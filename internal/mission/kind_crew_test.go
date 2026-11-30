package mission

import (
	"testing"
	"time"
)

// A step crew do is in the phase where ws says it stands, and is passed by
// what happens at it, or by whoever accepts it.
func TestCrewKind(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m, st := yoursAt(t, "Work: Fix it.\n   - in: `api`\n   - check: `go test ./...` passes")
	c := StepCtx{M: m, Step: st, Now: now}

	next := crewKind{}.Enter(c)
	if p := next.Phase; p == nil || p.Name != CrewStepStarting || p.Yield.Kind != YieldBusy || !p.Yield.Until.Equal(now.Add(crewStartWithin)) ||
		len(next.Effects) != 1 || next.Effects[0].Kind != EffectStartCrew {
		t.Fatalf("begins in %+v, doing %+v", next.Phase, next.Effects)
	}
	starting := *next.Phase
	until := now.Add(3 * time.Minute)

	for _, tc := range []struct {
		stand, who string
		until      time.Time
		phase      string
		yield      YieldKind
		by         string
		by2        time.Time // when it must be over by
	}{
		{stand: CrewStepWorking, who: "c2", phase: CrewStepWorking, yield: YieldAgent, by: "c2"},
		{stand: CrewStepChecking, phase: CrewStepChecking, yield: YieldBusy, by: "ws", by2: now.Add(crewCheckWithin)},
		{stand: CrewStepChecking, until: until, phase: CrewStepChecking, yield: YieldBusy, by: "ws", by2: until},
		{stand: CrewStepChecking, who: "judge", until: until, phase: CrewStepChecking, yield: YieldAgent, by: "judge", by2: until},
		{stand: CrewStepDeciding, until: until, phase: CrewStepDeciding, yield: YieldAgent, by: RoleOrchestrator, by2: until},
		{stand: CrewStepCrew, who: "c2", phase: CrewStepCrew, yield: YieldAsk},
		{stand: CrewStepYours, phase: CrewStepYours, yield: YieldAsk},
		{stand: CrewStepQueued, phase: CrewStepQueued, yield: YieldAsk},
		{stand: CrewStepAsked, phase: CrewStepAsked, yield: YieldAsk},
		{stand: CrewStepWaiting, who: "the platform team", phase: CrewStepWaiting, yield: YieldOutside, by: "the platform team"},
		{stand: CrewStepIdle, phase: CrewStepIdle, yield: YieldAsk},
		{stand: "", phase: CrewStepIdle, yield: YieldAsk}, // nothing says where: nobody's on it
	} {
		next := crewKind{}.On(c, starting, StepEvent{Kind: StepStood, Text: tc.stand, By: tc.who, Until: tc.until})
		p := next.Phase
		if p == nil || p.Name != tc.phase || p.Yield.Kind != tc.yield || p.Yield.Who != tc.by || !p.Yield.Until.Equal(tc.by2) || next.Exit != nil {
			t.Errorf("stood %q (%q): went to %+v, want %s (%s %q until %v)", tc.stand, tc.who, p, tc.phase, tc.yield, tc.by, tc.by2)
		}
	}
	// Said to stand where it is, it stays, its time running from when it
	// got there; other crew at it is somewhere else.
	if next := (crewKind{}).On(c, starting, StepEvent{Kind: StepStood, Text: CrewStepStarting, By: "ws"}); next.Phase != nil {
		t.Errorf("stood where it was: went to %+v", next.Phase)
	}
	working := crewPhase(CrewStepWorking, "c2", time.Time{}, now)
	if next := (crewKind{}).On(c, working, StepEvent{Kind: StepStood, Text: CrewStepWorking, By: "c3"}); next.Phase == nil || next.Phase.Yield.Who != "c3" {
		t.Errorf("other crew at work: went to %+v", next.Phase)
	}

	// Passed by what happened (nothing open refuses that), or by someone's
	// call (which something might).
	if x := (crewKind{}).On(c, working, StepEvent{Kind: StepPassed, By: "ws", Text: "checks met (round 2)"}).Exit; x == nil || x.By != "ws" || x.Why != "checks met (round 2)" || !x.Plain {
		t.Errorf("checks met: %+v", x)
	}
	if x := (crewKind{}).On(c, working, StepEvent{Kind: StepPassed, By: "you", Text: "you approved b1"}).Exit; x == nil || x.By != "you" || !x.Plain {
		t.Errorf("your approval of what shows them: %+v", x)
	}
	if x := (crewKind{}).On(c, working, StepEvent{Kind: StepAccepted, By: "orchestrator", Text: "looks done"}).Exit; x == nil || x.By != "orchestrator" || x.Plain {
		t.Errorf("accepted: %+v", x)
	}

	c.Stand, c.StandWho = CrewStepWorking, "c1"
	if p := (crewKind{}).Adopt(c); p.Name != CrewStepWorking || p.Yield.Who != "c1" {
		t.Errorf("adopted as %+v", p)
	}
}

// A step that waits for a call to start is held, whatever its kind, with
// whoever's making the call.
func TestHeldKind(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m, st := yoursAt(t, "Work: Fix it.\n   - in: `api`\n   - only if: the cause is in the cache")
	if k, ok := KindFor(st); !ok || k != (heldKind{}) {
		t.Fatalf("a step that applies only if is %T", k)
	}
	c := StepCtx{M: m, Step: st, Now: now, Done: "Step 1 is done. "}
	next := heldKind{}.Enter(c)
	if p := next.Phase; p == nil || p.Name != HeldDeciding || p.Yield.Kind != YieldAgent || len(next.Effects) != 1 || next.Effects[0].Kind != EffectHold || next.Effects[0].Text != "Step 1 is done. " {
		t.Fatalf("begins in %+v, doing %+v", next.Phase, next.Effects)
	}
	deciding := *next.Phase
	until := now.Add(time.Minute)
	if next := (heldKind{}).On(c, deciding, StepEvent{Kind: StepStood, Text: HeldYours}); next.Phase == nil || next.Phase.Name != HeldYours || next.Phase.Yield.Kind != YieldAsk {
		t.Errorf("the orchestrator's off, or done: went to %+v", next.Phase)
	}
	if next := (heldKind{}).On(c, deciding, StepEvent{Kind: StepStood, Text: HeldDeciding, Until: until}); next.Phase != nil {
		t.Errorf("stood where it was: went to %+v", next.Phase)
	}
	yours := heldPhase(HeldYours, c)
	if next := (heldKind{}).On(c, yours, StepEvent{Kind: StepStood, Text: HeldDeciding, Until: until}); next.Phase == nil || !next.Phase.Yield.Until.Equal(until) {
		t.Errorf("the orchestrator looks again: went to %+v", next.Phase)
	}
	// Nothing passes it while it's held: it's started, or skipped.
	if next := (heldKind{}).On(c, yours, StepEvent{Kind: StepAccepted, By: "you"}); next.Exit != nil {
		t.Errorf("accepted while held: %+v", next.Exit)
	}
	// Started, it's its own kind's.
	st.Record = &StageRecord{Go: &now}
	if k, ok := KindFor(st); !ok || k != (crewKind{}) {
		t.Errorf("once started it's %T", k)
	}
}
