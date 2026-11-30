package mission

import (
	"errors"
	"time"
)

// Step kinds as machines. A kind of step that's one says, as a table,
// what phase a step of it is in and what follows from what happens there:
// reached (Enter), then each event (On), until it exits, passed or
// skipped. It reads, and decides; it does nothing itself. What's to be
// done about it (a question asked of you, a look at its checks, a note
// kept) it gives back as effects, which ws runs (ops' advance), and what
// those come to reaches it as the next event.
//
// The phase is kept on the step's record (StageRecord.Phase), so where a
// step stands is said, not worked out again from what's around it.
// Every kind of a plan's step is one (KindOf), and a step that waits for
// a call to start is one while it's held (KindFor); a brief's stage,
// with no plan, isn't.

// StepPhase is the phase a step is in, for a step whose kind is a
// machine: what the kind calls it, how it waits, and since when.
type StepPhase struct {
	Name  string `toml:"name" json:"name"`
	Yield Yield  `toml:"yield" json:"yield"`
	// Epoch counts the step's phases, from 1: an event made for one that's
	// since been left (a look begun before you marked it done) says which
	// it was for, and is dropped.
	Epoch int       `toml:"epoch" json:"epoch"`
	Since time.Time `toml:"since" json:"since"`
	// By and Text are who brought it here and what they said as they did,
	// where what follows needs them (your answer, kept while ws looks).
	By   string `toml:"by,omitempty" json:"by,omitempty"`
	Text string `toml:"text,omitempty" json:"text,omitempty"`
}

// What happens at a step.
const (
	// StepLooked: ws looked at its checks. Results is what they came to,
	// Text that in words.
	StepLooked = "looked"
	// StepMarkedDone: someone said what it waits for has happened, or
	// that they've done it. Text is what they said.
	StepMarkedDone = "marked-done"
	// StepPassedAsIs: you passed it whatever its checks say.
	StepPassedAsIs = "passed-as-is"
	// StepAccepted: it was accepted outright (ws mission accept, or a
	// headline's "mark done"). Text is why.
	StepAccepted = "accepted"
	// StepTick: time passed. Now is the time, and Landed whether all the
	// mission's work has merged or landed.
	StepTick = "tick"
	// StepAnswered: you answered the step's task (Task) with Text.
	StepAnswered = "answered"
	// StepLanded: the step's capsule (Text, repo/name) landed.
	StepLanded = "landed"
	// StepPlannerAsked: the planner was asked, in the conversation Text.
	// StepPlannerFailed: it couldn't be (Text says why).
	StepPlannerAsked  = "planner-asked"
	StepPlannerFailed = "planner-failed"
	// StepTurnBegan, StepTurnEnded: a turn of the planner's in its
	// conversation began, or is over.
	StepTurnBegan = "turn-began"
	StepTurnEnded = "turn-ended"
	// StepPlanProposed: the planner wrote a revision that's yours to
	// confirm. StepPlanWritten: the plan's written with the steps after
	// the planner's (Text says how).
	StepPlanProposed = "plan-proposed"
	StepPlanWritten  = "plan-written"
	// StepStood: ws moved the step by its own hand (opened its pull
	// request, read what GitHub says of it), and says where it now
	// stands: Text is where, By who's at it, where someone is.
	StepStood = "stood"
	// StepPRMerged: the step's pull request (from the capsule Text)
	// merged.
	StepPRMerged = "pr-merged"
	// StepPassed: it's done, by what happened at it (its checks met, its
	// verifier's bundle showing them, every run of it done): Text says
	// what, By for whom it's recorded.
	StepPassed = "passed"
)

// StepEvent is something that happened at a step.
type StepEvent struct {
	Kind    string
	By      string // you, ws, orchestrator
	Text    string
	Results []CheckResult
	// Epoch is the phase it was made for; 0 for whichever it's in.
	Epoch  int
	Now    time.Time
	Landed bool
	// Task is the task of yours it answers.
	Task *Task
	// Until is, for a StepStood where an agent or ws is at the step, the
	// time their turn must be over by, where something says.
	Until time.Time
}

// What ws does for a step, as its kind asks.
const (
	// EffectWatch: start waiting for what it waits on, from now.
	EffectWatch = "watch"
	// EffectAsk: ask you at the step (Verb, Text, Options).
	EffectAsk = "ask"
	// EffectLook: look at its checks now; what they come to is a
	// StepLooked.
	EffectLook = "look"
	// EffectNote: keep Text, what By said as it passed, as a decision.
	EffectNote = "note"
	// EffectAnswered: the step's task (Task, or with 0, the one open at
	// it) is answered with Text, by By. Keep leaves it open: the step
	// stays yours.
	EffectAnswered = "answered"
	// EffectActed: you acted on the mission.
	EffectActed = "acted"
	// EffectDecide: keep Text as a decision of By's, the answer to what
	// Asked asked.
	EffectDecide = "decide"
	// EffectWake: have the orchestrator look, for Text (its trigger).
	EffectWake = "wake"
	// EffectAskPlanner: ask the planner, in its conversation, Text. It
	// comes to a StepPlannerAsked, or a StepPlannerFailed.
	EffectAskPlanner = "ask-planner"
	// EffectOpenPR: open the step's pull request, or pull requests, Text
	// what's to be said of the step before. It comes to a StepStood.
	EffectOpenPR = "open-pr"
	// EffectUnask: what ws asked you of its own, at no step, is moot.
	EffectUnask = "unask"
	// EffectStartCrew: start the step's crew (or its verifier), or queue
	// them for you. It comes to a StepStood.
	EffectStartCrew = "start-crew"
	// EffectHold: have whoever makes the call at a step that waits for
	// one make it: the orchestrator, or you. It comes to a StepStood.
	EffectHold = "hold"
	// EffectSendBack: send the step back to its crew, with what its
	// checks found unmet. EffectMoreTime: give its crew more time.
	// EffectWrapUp: have its crew wrap up, its time out.
	EffectSendBack = "send-back"
	EffectMoreTime = "more-time"
	EffectWrapUp   = "wrap-up"
)

// Effect is one thing for ws to do.
type Effect struct {
	Kind    string
	Verb    string
	Text    string
	Options []string
	By      string
	Task    int
	Keep    bool
	Asked   *Asked
}

// StepExit is a step leaving its kind's machine: passed, by whom and
// why. Settled says how, for what the orchestrator asked at it
// meanwhile, which its passing settles.
type StepExit struct {
	By      string
	Why     string
	Settled string
	// After is what ws does once it has passed: not if it couldn't be.
	After []Effect
	// Plain: it's passed by what happened (its capsule landed), not by
	// someone's call to pass it, which what's open on the mission (a
	// review asking for changes) could refuse.
	Plain bool
}

// Next is what follows an event: the phase the step's now in (nil where
// it stays), what ws is to do, and its exit, if it's leaving. Said is
// what happened, in words. A Next with nothing in it is an event that
// isn't the kind's to act on (Unhandled): an answer to something its
// kind didn't ask is answered as any other.
type Next struct {
	Phase   *StepPhase
	Effects []Effect
	Exit    *StepExit
	Said    string
}

// Unhandled reports whether the kind had nothing to say of the event.
func (n Next) Unhandled() bool {
	return n.Phase == nil && len(n.Effects) == 0 && n.Exit == nil && n.Said == ""
}

// StepCtx is what a kind reads of the step it's asked about.
type StepCtx struct {
	M    *Mission
	Step StageState
	Now  time.Time
	// Done is what's to be said of the step before, as this one's
	// reached ("Step 1 is done. "), and Left what the crew who last
	// handed off said is left to do.
	Done, Left string
	// Look is what a Review step looks at and how it's passed, in words,
	// and Capsule the capsule a step's work is in (repo/name), where the
	// mission has one there.
	Look, Capsule string
	// OrchestratorOn is whether the orchestrator's there to be woken.
	OrchestratorOn bool
	// Stand is where the step stands, as ws reads it off the mission's
	// records, for a kind whose phase follows what ws does at it (an Open
	// Pull Request step), and StandWho who's at it, where someone is.
	Stand, StandWho string
	// StandUntil is the time whoever's at it must be done by, where
	// something says (the orchestrator's run, the checks' limit).
	StandUntil time.Time
}

// StepKind is a kind of step, as a machine.
type StepKind interface {
	// Enter is the step reached: the phase it begins in.
	Enter(c StepCtx) Next
	// On is an event at a step in phase p.
	On(c StepCtx, p StepPhase, e StepEvent) Next
	// Adopt is the phase of a step reached before phases were kept, as
	// its record and the mission's tasks show it.
	Adopt(c StepCtx) StepPhase
}

// KindOf is the machine a step's kind is, for the kinds that are one.
func KindOf(st *Step) (StepKind, bool) {
	if st == nil {
		return nil, false
	}
	switch st.Type {
	case StepWait:
		return waitKind{}, true
	case StepReview, StepDecide, StepLand:
		return yoursKind{}, true
	case StepPlan:
		return planKind{}, true
	case StepOpenPR:
		return prKind{}, true
	case StepWork, StepVerify:
		return crewKind{}, true
	}
	return nil, false
}

// Phase is the step's phase, for a step whose kind is a machine: nil
// before the mission reaches it, or for one reached before phases were
// kept.
func (s StageState) Phase() *StepPhase {
	if s.Record == nil {
		return nil
	}
	return s.Record.Phase
}

// ErrNotForPhase is an event made for a phase the step has since left.
var ErrNotForPhase = errors.New("the step has left the phase that was for")

// AtStep runs decide on step n of the mission's plan, inside one write of
// its record, and keeps the phase decide gives back (nil: it stays) as
// the step's next, its epoch the one after. decide is given the mission
// and the step as they stand in that write, so what it decides is
// decided on what's so, and nothing else moves the step between its
// deciding and its phase being kept. ErrStageMoved where the mission
// isn't at step n any more; decide's own error leaves the record as it
// was.
func (s Store) AtStep(slug string, n int, decide func(m *Mission, st StageState) (*StepPhase, error)) error {
	brief, _ := s.ReadBrief(slug)
	_, err := s.Update(slug, func(m *Mission) error {
		states, _ := m.StageProgress(brief)
		st, err := PickStage(states, n)
		if err != nil || !st.Current {
			return ErrStageMoved
		}
		next, err := decide(m, st)
		if err != nil || next == nil {
			return err
		}
		p := *next
		r := recordFor(m, m.Route(brief), st.Stage)
		p.Epoch = 1
		if r.Phase != nil {
			p.Epoch = r.Phase.Epoch + 1
		}
		if p.Since.IsZero() {
			p.Since = now()
		}
		r.Phase = &p
		return nil
	})
	return err
}
