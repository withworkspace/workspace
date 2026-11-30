package mission

import (
	"fmt"
	"strings"
	"time"
)

// Plan, as a machine: the planner's step, where it writes the steps after
// its own from what the steps before made. Its phases:
//
//	planning   the planner's been asked, or is at work in its conversation
//	proposed   it wrote a revision that's yours to confirm
//	unwritten  it had its turn and didn't write them (it asked, couldn't
//	           be asked, or its turn was lost): yours, to answer it or
//	           write them yourself and go on
//
// and what moves it between them:
//
//	the plan written (by the planner, or its revision accepted) → passed
//	the planner's turn begins        → planning
//	the planner's turn ends          → unwritten, unless it's proposed
//	a revision proposed              → proposed
//	the planner couldn't be asked    → unwritten, and you're asked
//	go on, or accepted               → passed, by you
//	the daemon restarts, at planning → unwritten (the turn went with it)
type planKind struct{}

// The phases of a Plan step.
const (
	PlanPlanning  = "planning"
	PlanProposed  = "proposed"
	PlanUnwritten = "unwritten"
)

// plannerWithin is how long a turn of the planner's at its step is
// expected to take: past it, the phase is reported as overdue. Nothing
// follows from that by itself: a turn ends when its run does, or goes
// with the daemon that ran it.
var plannerWithin = 30 * time.Minute

func planPlanning(now time.Time) StepPhase {
	return StepPhase{Name: PlanPlanning, Yield: agentYield("planner", now.Add(plannerWithin))}
}

func (planKind) Enter(c StepCtx) Next {
	st := c.Step
	ask := fmt.Sprintf("%sThe mission has reached step %d, yours: %s\n\nWrite the steps after it, from what the steps before it made, and write the plan with them. Once you have, ws passes this step and moves on.", c.Done, st.N, sentenceOf(st.Plain()))
	if st.Step.Makes != "" {
		ask += fmt.Sprintf(" It makes: %s.", strings.TrimSuffix(st.Step.Makes, "."))
	}
	p := planPlanning(c.Now)
	// Done is kept on the phase: if the planner can't be asked, you are,
	// with the same words of the step before.
	p.Text = c.Done
	return Next{Phase: &p, Effects: []Effect{{Kind: EffectAskPlanner, Text: ask}}}
}

func (planKind) Adopt(c StepCtx) StepPhase {
	if _, asked := c.M.StepTask(c.Step.N); asked || c.M.Planning == nil {
		return StepPhase{Name: PlanUnwritten, Yield: askYou}
	}
	p := planPlanning(c.M.Planning.Since)
	p.Since = c.M.Planning.Since
	return p
}

func (planKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	st := c.Step
	unwritten := StepPhase{Name: PlanUnwritten, Yield: askYou}
	switch e.Kind {
	case StepPlannerAsked:
		return Next{Said: fmt.Sprintf("step %d is the planner's: asked in %s to write the next steps, then the mission moves on", st.N, e.Text)}
	case StepPlannerFailed:
		// The planner can't be asked: the user writes what's after it.
		text := fmt.Sprintf("%sStep %d is the planner's: %s Could not ask the planner (%s): write the next steps in the plan, then go on.", p.Text, st.N, sentenceOf(st.Plain()), e.Text)
		return Next{Phase: &unwritten, Effects: []Effect{{Kind: EffectAsk, Verb: TaskApprove, Text: text}},
			Said: fmt.Sprintf("could not ask the planner at step %d: asking the user to write the next steps", st.N)}
	case StepTurnBegan:
		if p.Name == PlanPlanning && c.Now.Before(p.Yield.Until.Add(-plannerWithin/2)) {
			return Next{} // at it already, and lately
		}
		again := planPlanning(c.Now)
		return Next{Phase: &again}
	case StepTurnEnded:
		if p.Name == PlanPlanning {
			return Next{Phase: &unwritten}
		}
	case StepPlanProposed:
		proposed := StepPhase{Name: PlanProposed, Yield: lookYou}
		return Next{Phase: &proposed}
	case StepPlanWritten:
		return Next{Exit: &StepExit{By: "planner", Why: e.Text, Plain: true}}
	case StepAccepted:
		return Next{Exit: &StepExit{By: e.By, Why: e.Text}}
	case StepRestarted:
		// The planner's turn went with the daemon before this one.
		if p.Name == PlanPlanning {
			return Next{Phase: &unwritten}
		}
	case StepAnswered:
		// What ws asked when the planner couldn't be: go on, once the
		// steps after are written.
		task := 0
		asked := &Asked{By: RoleOrchestrator}
		if t := e.Task; t != nil {
			if t.Verb != TaskApprove {
				return Next{}
			}
			task = t.N
			asked = &Asked{By: firstNonEmpty(t.By, RoleOrchestrator), Text: oneLineOf(t.Text)}
		}
		answered := func(keep bool) Effect {
			return Effect{Kind: EffectAnswered, Task: task, Text: e.Text, By: e.By, Keep: keep}
		}
		decision := Effect{Kind: EffectDecide, Text: e.Text, By: e.By, Asked: asked}
		switch {
		case strings.EqualFold(e.Text, CheckInGoOn):
			return Next{Effects: []Effect{answered(false)}, Exit: &StepExit{By: "you", Why: "the user went on"}}
		case strings.EqualFold(e.Text, CheckInNotYet):
			// Put aside: the step says it's yours without the question.
			return Next{Effects: []Effect{answered(false)}, Said: fmt.Sprintf("step %d stays yours: write the next steps, then go on", st.N)}
		case !c.OrchestratorOn:
			return Next{Effects: []Effect{decision, answered(true)},
				Said: "orchestrator is off ([orchestrator] enabled = false): act on the answer yourself"}
		}
		return Next{Effects: []Effect{decision, answered(true), {Kind: EffectWake, Text: "answer"}},
			Said: fmt.Sprintf("passed to the orchestrator; step %d stays yours", st.N)}
	}
	return Next{}
}
