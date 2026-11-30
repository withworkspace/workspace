package mission

import "time"

// A step that waits for someone's call to start (it applies only if, or
// runs in each of several repos), as a machine: whatever its kind, until
// it's started or skipped it's held. Its phases:
//
//	deciding  the orchestrator's making the call
//	yours     it's yours to make: go on, name its repos, or skip it
//
// It leaves held when it's started (the mission then reaches it as its
// own kind, and it begins there) or skipped (it's passed, not done).
type heldKind struct{}

// The phases of a held step.
const (
	HeldDeciding = "deciding"
	HeldYours    = "yours"
)

// heldRests is whose call a held step is: yours once you've been asked
// to make it; else the orchestrator's while its run's under way; else
// yours.
func heldRests(c StepCtx) StepPhase {
	_, asked := c.M.StepTask(c.Step.N)
	if r := c.M.Orchestrating; !asked && r != nil && c.Now.Before(r.Until) {
		return StepPhase{Name: HeldDeciding, Yield: agentYield(RoleOrchestrator, r.Until)}
	}
	return StepPhase{Name: HeldYours, Yield: askYou}
}

func (heldKind) Enter(c StepCtx) Next {
	// The orchestrator's asked first, or with it off, you: its phase is
	// where that leaves it.
	p := StepPhase{Name: HeldDeciding, Yield: agentYield(RoleOrchestrator, time.Time{})}
	return Next{Phase: &p, Effects: []Effect{{Kind: EffectHold, Text: c.Done}}}
}

func (heldKind) Adopt(c StepCtx) StepPhase { return heldRests(c) }

func (heldKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	switch e.Kind {
	case StepMoved, StepTick, StepRestarted:
		// Whose call it is, as the orchestrator's run begins and ends.
		return to(p, heldRests(c))
	}
	return Next{}
}

// KindFor is the machine step st is, as it stands: held, while it waits
// for someone's call to start, else its own kind's (KindOf).
func KindFor(st StageState) (StepKind, bool) {
	if st.Step == nil {
		return nil, false
	}
	if st.Held() {
		return heldKind{}, true
	}
	return KindOf(st.Step)
}
