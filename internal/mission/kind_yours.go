package mission

import (
	"fmt"
	"strings"
)

// A step that's yours, as a machine: Review (look at what the steps
// before made, and go on), Decide (answer a question only you can) and
// Land (land a capsule of a repo with no pull requests). It has one
// phase, asked: ws asks you as the mission reaches it, and it stays yours
// until you pass it.
//
//	go on (Review, Land)        → passed
//	an answer (Decide)          → passed, the answer kept as the decision
//	not yet                     → stays
//	anything else (Review, Land) → stays, kept as a decision, and the
//	                               orchestrator's woken with it
//	accepted (your review approved what it looks at, ws mission accept)
//	                            → passed
//	its capsule landed (Land)   → passed
type yoursKind struct{}

// YoursAsked is the one phase of a step that's yours.
const YoursAsked = "asked"

func yoursPhase(st StageState) StepPhase {
	p := StepPhase{Name: YoursAsked, Yield: lookYou}
	switch st.Step.Type {
	case StepDecide:
		p.Yield = askYou
	case StepLand:
		p.Yield = doYou
	}
	return p
}

func (yoursKind) Enter(c StepCtx) Next {
	st := c.Step
	what := sentenceOf(st.Plain())
	p := yoursPhase(st)
	ask := Effect{Kind: EffectAsk, Verb: TaskReview, Options: []string{CheckInGoOn, CheckInNotYet}}
	said := fmt.Sprintf("step %d waits for the user's review", st.N)
	switch st.Step.Type {
	case StepDecide:
		ask.Verb, ask.Options = TaskAnswer, []string{CheckInNotYet}
		ask.Text = fmt.Sprintf("%sStep %d is yours to decide: %s", c.Done, st.N, what)
		if st.Step.From != "" {
			ask.Text += fmt.Sprintf(" Options: %s.", strings.TrimSuffix(st.Step.From, "."))
		}
		ask.Text += " Your answer passes the step."
		said = fmt.Sprintf("step %d waits for the user's decision", st.N)
	case StepLand:
		capsule := c.Capsule
		if capsule == "" {
			capsule = "the mission's capsule"
		}
		ask.Verb = TaskLand
		ask.Text = fmt.Sprintf("%sStep %d is yours: land %s (Land on the capsule, or ws land). Passes once landed; go on if landed some other way.", c.Done, st.N, capsule)
		said = fmt.Sprintf("step %d waits for the user to land", st.N)
	default:
		ask.Text = fmt.Sprintf("%sStep %d is yours to review: %s%s", c.Done, st.N, what, c.Look)
	}
	return Next{Phase: &p, Effects: []Effect{ask}, Said: said}
}

func (yoursKind) Adopt(c StepCtx) StepPhase { return yoursPhase(c.Step) }

func (yoursKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	st := c.Step
	switch e.Kind {
	case StepAccepted:
		return Next{Exit: &StepExit{By: e.By, Why: e.Text}}
	case StepLanded:
		if st.Step.Type != StepLand {
			return Next{}
		}
		return Next{Exit: &StepExit{By: "you", Why: e.Text + " landed", Plain: true}}
	case StepAnswered:
		task := 0
		asked := &Asked{By: RoleOrchestrator}
		if t := e.Task; t != nil {
			if t.Verb != TaskReview && t.Verb != TaskAnswer && t.Verb != TaskLand {
				return Next{} // not what it asked as the mission reached it
			}
			task = t.N
			asked = &Asked{By: firstNonEmpty(t.By, RoleOrchestrator), Text: oneLineOf(t.Text)}
		}
		answered := func(keep bool) Effect {
			return Effect{Kind: EffectAnswered, Task: task, Text: e.Text, By: e.By, Keep: keep}
		}
		decision := Effect{Kind: EffectDecide, Text: e.Text, By: e.By, Asked: asked}
		goOn, notYet := strings.EqualFold(e.Text, CheckInGoOn), strings.EqualFold(e.Text, CheckInNotYet)
		stays := fmt.Sprintf("step %d stays yours", st.N)
		switch {
		case notYet:
			return Next{Effects: []Effect{answered(true)}, Said: stays}
		case st.Step.Type == StepDecide:
			// The answer is the decision, and passes the step.
			return Next{Effects: []Effect{decision, answered(false)}, Exit: &StepExit{By: "you", Why: "decided: " + oneLineOf(e.Text)}}
		case goOn:
			return Next{Effects: []Effect{answered(false)}, Exit: &StepExit{By: "you", Why: "the user went on"}}
		case !c.OrchestratorOn:
			return Next{Effects: []Effect{decision, answered(true)},
				Said: "orchestrator is off ([orchestrator] enabled = false): act on the answer yourself"}
		}
		// What's to change, or anything else said: a decision whoever
		// comes next should know, and the orchestrator's to act on.
		return Next{Effects: []Effect{decision, answered(true), {Kind: EffectWake, Text: "answer"}},
			Said: "passed to the orchestrator; " + stays}
	}
	return Next{}
}
