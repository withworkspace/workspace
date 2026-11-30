package mission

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

// The phases of a held step, which are also where ws says it stands.
const (
	HeldDeciding = "deciding"
	HeldYours    = "yours"
)

func heldPhase(stand string, c StepCtx) StepPhase {
	if stand == HeldDeciding {
		return StepPhase{Name: HeldDeciding, Yield: agentYield(RoleOrchestrator, c.StandUntil)}
	}
	return StepPhase{Name: HeldYours, Yield: askYou}
}

func (heldKind) Enter(c StepCtx) Next {
	// The orchestrator's asked first: its phase is where that leaves it.
	p := heldPhase(HeldDeciding, c)
	return Next{Phase: &p, Effects: []Effect{{Kind: EffectHold, Text: c.Done}}}
}

func (heldKind) Adopt(c StepCtx) StepPhase { return heldPhase(c.Stand, c) }

func (heldKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	if e.Kind != StepStood {
		return Next{}
	}
	c.StandUntil = e.Until
	next := heldPhase(e.Text, c)
	if next.Name == p.Name {
		return Next{}
	}
	return Next{Phase: &next}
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
