package mission

import (
	"errors"
	"slices"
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
	// StepLookAsked: you asked ws to look now at what a watched Wait
	// waits for, and it's looking.
	StepLookAsked = "look-asked"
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
	// StepLandAsked: you asked for the step's capsule (Text, repo/name)
	// to be landed, and ws is landing it. StepLandFailed: it wasn't.
	StepLandAsked  = "land-asked"
	StepLandFailed = "land-failed"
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
	// StepMoved: something around the step moved (its pull request as
	// GitHub was seen to say it stands, crew started or stopped, a
	// question asked or answered). A kind whose phases rest where the
	// mission's record puts them looks at where that is now.
	StepMoved = "moved"
	// StepRestarted: the workspace's daemon started again. What it was
	// doing for the step when the one before it went is gone, but for
	// what it runs again by itself (a step's checks, a pull request being
	// written, the orchestrator's run): a kind in the middle of something
	// that went with it says what follows.
	StepRestarted = "restarted"
	// StepSettled: what the step was in the middle of is over, and
	// nothing more follows from it: it's where it rests.
	StepSettled = "settled"
	// StepPRMerged: the step's pull request (from the capsule Text)
	// merged. StepPROpened: ws has opened the step's pull requests, or
	// tried to.
	StepPRMerged = "pr-merged"
	StepPROpened = "pr-opened"
	// StepMergeAsked: you asked for the step's pull request (Text,
	// repo#N) to be merged, at the commit you saw it at (Said).
	// StepMergeFailed: it wasn't (Text says why).
	StepMergeAsked  = "merge-asked"
	StepMergeFailed = "merge-failed"
	// StepReadyAsked: the step's draft pull request (Text, repo#N) is
	// being marked ready for review, as By asked. What comes of it is a
	// StepSettled.
	StepReadyAsked = "ready-asked"
	// StepPassed: it's done, by what happened at it (its checks met, its
	// verifier's bundle showing them, every run of it done): Text says
	// what, By for whom it's recorded.
	StepPassed = "passed"
	// StepStarted: ws tried to start its crew. Text is how that came out
	// (StartLaunched…), Who the crew, Said what ws said of it.
	StepStarted = "started"
	// StepCrewDone: crew (Who) reported done. Unchecked: at a step with
	// something to check, which hasn't been.
	StepCrewDone = "crew-done"
	// StepChecked: a round of its checks is recorded (Checked).
	StepChecked = "checked"
	// StepCrewEnded: crew's (Who) session ended. Stopped: someone stopped
	// it.
	StepCrewEnded = "crew-ended"
	// StepWoke: the orchestrator was asked to look, for Text (its
	// trigger), and didn't take it: it's off, or it's looked at this
	// already. (One it takes is marked on the mission's record, which is
	// where a step that rests on it finds it.)
	StepWoke = "woke"
	// StepUpTried: ws tried to start the step again a level up (OK: it
	// did, and Said says what).
	StepUpTried = "step-up-tried"
	// StepToldCrew: ws told its crew something (OK: it reached them).
	StepToldCrew = "told-crew"
	// StepSentBack: ws sent the work back to the crew who made it (OK),
	// or couldn't (Text says why).
	StepSentBack = "sent-back"
	// StepPassFailed: ws tried to pass it, as its kind said, and
	// couldn't: Text says why.
	StepPassFailed = "pass-failed"
	// StepChecksFailed: ws couldn't run its checks, or keep what they
	// came to (Text says why), for the done of its crew Who.
	StepChecksFailed = "checks-failed"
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
	// Who is the crew it's of, and Said what ws said as it happened.
	Who, Said string
	// OK, Stopped and Unchecked say how it came out, by its kind: see
	// each event.
	OK, Stopped, Unchecked bool
	// Settles, for a StepTurnEnded: the step's checks came round met
	// while this crew were in a turn, and wait on its ending.
	Settles bool
	// Checked is a round of the step's checks, and what's so around it.
	Checked *Checked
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
	// EffectWake: have the orchestrator look, for Text (its trigger), at
	// what crew (Who) did. Where it doesn't take it, that comes to a
	// StepWoke that says so.
	EffectWake = "wake"
	// EffectAskPlanner: ask the planner, in its conversation, Text. It
	// comes to a StepPlannerAsked, or a StepPlannerFailed.
	EffectAskPlanner = "ask-planner"
	// EffectOpenPR: open the step's pull request, or pull requests, Text
	// what's to be said of the step before. It comes to a StepPROpened.
	EffectOpenPR = "open-pr"
	// EffectUnask: what ws asked you of its own, at no step, is moot.
	EffectUnask = "unask"
	// EffectStartCrew: start the step's crew (or its verifier), or queue
	// them for you. It comes to a StepStarted.
	EffectStartCrew = "start-crew"
	// EffectHold: have whoever makes the call at a step that waits for
	// one make it: the orchestrator, or you. It comes to a StepMoved.
	EffectHold = "hold"
	// EffectSendBack: send the step back to its crew, with what its
	// checks found unmet. EffectMoreTime: give its crew more time.
	// EffectWrapUp: have its crew wrap up, its time out.
	EffectSendBack = "send-back"
	EffectMoreTime = "more-time"
	EffectWrapUp   = "wrap-up"
	// EffectRunChecks: run the checks of the step crew (Who) reported
	// done at. It comes to a StepChecked.
	EffectRunChecks = "run-checks"
	// EffectRecheck: look again at the step's latest round of checks,
	// which crew (Who) were in a turn for. It comes to a StepChecked.
	EffectRecheck = "recheck"
	// EffectLog: say Text in the mission's log, as ws.
	EffectLog = "log"
	// EffectTellCrew: tell crew (Who) Text. It comes to a StepToldCrew.
	EffectTellCrew = "tell-crew"
	// EffectStepUp: start the step again a level up, where its crew ran
	// at a level with one above. It comes to a StepUpTried.
	EffectStepUp = "step-up"
	// EffectInstanceDone: the step's run in the capsule Text is done (By,
	// Why): the step, once every run is.
	EffectInstanceDone = "instance-done"
	// EffectSendBackWork: send the work a Verify step found unmet back
	// to the crew who made it (Who). It comes to a StepSentBack.
	EffectSendBackWork = "send-back-work"
	// EffectMerge: have the step's pull request Text (repo#N) merged, at
	// the commit Why. It's done behind: its merge is a StepPRMerged, as
	// any is, and its not merging a StepMergeFailed.
	EffectMerge = "merge"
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
	// Who is the crew it's for, Why what's recorded of it, and Checked
	// the round of checks it follows, which comes back with what it comes
	// to.
	Who, Why string
	Checked  *Checked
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
	// OrElse, where set, has a pass that fails put to the kind as a
	// StepPassFailed with it, for the kind to say what follows; without
	// it, the failure is whoever asked's to hear.
	OrElse *Checked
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
	// Capsules are the capsules the step's work is in (repo/name): one,
	// or with a step that runs in several repos, each.
	Capsules []string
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
// deciding and its phase being kept. in, where given, is kept as the
// capsules the step's work is in. ErrStageMoved where the mission isn't
// at step n any more; decide's own error leaves the record as it was.
func (s Store) AtStep(slug string, n int, in []string, decide func(m *Mission, st StageState) (*StepPhase, error)) error {
	brief, _ := s.ReadBrief(slug)
	_, err := s.update(slug, false, func(m *Mission) error {
		states, _ := m.StageProgress(brief)
		st, err := PickStage(states, n)
		if err != nil || !st.Current {
			return ErrStageMoved
		}
		next, err := decide(m, st)
		if err != nil {
			return err
		}
		r := recordFor(m, m.Route(brief), st.Stage)
		if len(in) > 0 && !slices.Equal(r.In, in) {
			r.In = in
		}
		if next == nil {
			return nil
		}
		p := *next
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

// rest keeps the step the mission's at where its record now puts it, for
// a kind whose phases rest on the record (a step crew do, an Open Pull
// Request step, one that waits for a call to start): each such kind is
// put a StepMoved, and the phase it gives, if it's elsewhere, is kept.
// It's run in every write of a mission's record (Store.Update), so
// nothing that changes what a step rests on (crew started or gone, a
// task asked or answered, a pull request seen to stand differently) can
// leave its phase behind, whoever wrote it. A step in the middle of
// something stays there: only what that waits on moves it. A step of any
// kind that's begun with no phase kept (crew started on it by hand, or
// reached before phases were kept) is adopted here, as its record shows.
func (m *Mission) rest(at time.Time) {
	if m.Plan == nil {
		return
	}
	states, _ := m.StageProgress("")
	st, ok := CurrentStage(states)
	if !ok || st.Step == nil || st.Record == nil {
		return
	}
	kind, ok := KindFor(st)
	if !ok {
		return
	}
	c := StepCtx{M: m, Step: st, Now: at, Capsules: st.CapsulesIn(m)}
	if st.Record.Phase == nil {
		// Begun (crew joined it, it was reached before phases were
		// kept), with no phase kept: its kind adopts it as its record
		// shows, and that's kept from now.
		p := kind.Adopt(c)
		p.Epoch = 1
		if p.Since.IsZero() {
			p.Since = at
		}
		recordFor(m, m.Plan.Stages(), st.Stage).Phase = &p
		return
	}
	switch kind.(type) {
	case crewKind, prKind, heldKind:
	default:
		return
	}
	next := kind.On(c, *st.Record.Phase, StepEvent{Kind: StepMoved, Now: at})
	if next.Phase == nil {
		return
	}
	r := recordFor(m, m.Plan.Stages(), st.Stage)
	p := *next.Phase
	p.Epoch = r.Phase.Epoch + 1
	if p.Since.IsZero() {
		p.Since = at
	}
	r.Phase = &p
}

// CapsulesIn is the capsules the step's work is in (repo/name): each
// run's, for a step that runs in several repos; else as ws found them
// when the mission reached it (StageRecord.In); else, where that isn't
// kept, the mission's capsules the step names, or its only one.
func (s StageState) CapsulesIn(m *Mission) []string {
	var out []string
	if ins := s.Instances(); len(ins) > 0 {
		for _, in := range ins {
			if in.Capsule != "" {
				out = append(out, in.Capsule)
			}
		}
		return out
	}
	if s.Record != nil && len(s.Record.In) > 0 {
		return s.Record.In
	}
	named := s.NamedCapsules()
	for _, c := range m.Capsules {
		at := c.Repo + "/" + c.Name
		if slices.Contains(named, at) || slices.Contains(named, c.Repo) {
			out = append(out, at)
		}
	}
	if len(out) == 0 && len(named) == 0 && len(m.Capsules) == 1 {
		out = []string{m.Capsules[0].Repo + "/" + m.Capsules[0].Name}
	}
	return out
}
