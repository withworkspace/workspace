package mission

import "time"

// Work and Verify, as a machine: the steps crew do. What starts their
// crew, runs and judges their checks, wakes the orchestrator and sends
// work back is ws's (ops' startStage, RunChecks, Orchestrate): each time
// one of those has moved the step, ws says where it now stands, and its
// kind keeps that as its phase. Its phases, most telling first:
//
//	checking  ws is running its checks, or the judge is reading them
//	starting  ws is starting its crew
//	working   crew are at work on it
//	deciding  the orchestrator is looking at it
//	crew      its crew wait on you: a question, a permission, a reply
//	yours     ws asked you something at it (its checks, its time, going on)
//	queued    crew are queued for you to launch
//	asked     a question's open beside it, for you
//	waiting   it waits on something outside, as the orchestrator said
//	idle      nobody's on it, and nothing's asked: yours to start again
//
// It's passed when its checks are met (or its verifier's bundle shows
// them), or by whoever accepts it.
type crewKind struct{}

// The phases of a step crew do, which are also where ws says it stands
// (StepStood's Text).
const (
	CrewStepChecking = "checking"
	CrewStepStarting = "starting"
	CrewStepWorking  = "working"
	CrewStepDeciding = "deciding"
	CrewStepCrew     = "crew"
	CrewStepYours    = "yours"
	CrewStepQueued   = "queued"
	CrewStepAsked    = "asked"
	CrewStepWaiting  = "waiting"
	CrewStepIdle     = "idle"
)

// How long ws's own parts of a crew's step may take, where nothing else
// says: starting its crew, and checking it (its commands, then the
// judge).
var (
	crewStartWithin = 10 * time.Minute
	crewCheckWithin = 30 * time.Minute
)

// crewPhase is the phase a stand is, at now: who's at it, and until when,
// where the stand says.
func crewPhase(stand, who string, until, now time.Time) StepPhase {
	orUntil := func(d time.Duration) time.Time {
		if until.IsZero() {
			return now.Add(d)
		}
		return until
	}
	switch stand {
	case CrewStepChecking:
		if who != "" && who != "ws" {
			return StepPhase{Name: stand, Yield: agentYield(who, orUntil(crewCheckWithin))}
		}
		return StepPhase{Name: stand, Yield: busyYield(orUntil(crewCheckWithin))}
	case CrewStepStarting:
		return StepPhase{Name: stand, Yield: busyYield(orUntil(crewStartWithin))}
	case CrewStepWorking:
		return StepPhase{Name: stand, Yield: agentYield(who, time.Time{})}
	case CrewStepDeciding:
		return StepPhase{Name: stand, Yield: agentYield(RoleOrchestrator, until)}
	case CrewStepWaiting:
		return StepPhase{Name: stand, Yield: outsideYield(who)}
	case CrewStepCrew, CrewStepYours, CrewStepQueued, CrewStepAsked:
		return StepPhase{Name: stand, Yield: askYou}
	}
	return StepPhase{Name: CrewStepIdle, Yield: askYou}
}

func (crewKind) Enter(c StepCtx) Next {
	p := crewPhase(CrewStepStarting, "", time.Time{}, c.Now)
	return Next{Phase: &p, Effects: []Effect{{Kind: EffectStartCrew}}}
}

func (crewKind) Adopt(c StepCtx) StepPhase {
	return crewPhase(c.Stand, c.StandWho, c.StandUntil, c.Now)
}

func (crewKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	switch e.Kind {
	case StepStood:
		next := crewPhase(e.Text, e.By, e.Until, c.Now)
		if next.Name == p.Name && next.Yield.Kind == p.Yield.Kind && next.Yield.Who == p.Yield.Who {
			return Next{} // where it was: its time runs from when it got there
		}
		return Next{Phase: &next}
	case StepPassed:
		return Next{Exit: &StepExit{By: e.By, Why: e.Text, Plain: true}}
	case StepAccepted:
		return Next{Exit: &StepExit{By: e.By, Why: e.Text}}
	}
	return Next{}
}
