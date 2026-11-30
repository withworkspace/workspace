package mission

import (
	"fmt"
	"strings"
	"time"
)

// Work and Verify, as a machine: the steps crew do. Their phases are of
// two sorts. Those something's in the middle of are entered and left by
// what happens, and nothing else moves them:
//
//	starting  ws is starting its crew
//	checking  ws is running its checks, or the judge is reading them
//	settling  its checks are met, and it passes once its crew's turn ends
//	passing   ws is passing it
//	deciding  the orchestrator is looking at it
//
// and those it rests in, which are where the mission's record puts it
// (crewRests), looked at again whenever something around it moves:
//
//	working   crew are on it
//	yours     ws asked you something at it (its checks, its time, going on)
//	queued    crew are queued for you to launch
//	asked     a question's open beside it, for you
//	waiting   it waits on something outside, as the orchestrator said
//	idle      nobody's on it, and nothing's asked: yours to start again
//
// What moves it:
//
//	reached                     → starting, and ws starts its crew: they're
//	                              up (working), queued, or it couldn't
//	                              (yours, asked why)
//	crew report done            → checking, where there's something to
//	                              check; else the orchestrator's woken
//	a round of checks           → by what it came to (checked, verified)
//	its crew's turn ends        → settling: looked at again; else the
//	                              orchestrator's woken, where it's its
//	its crew's session ends     → the orchestrator's woken, unless you
//	                              stopped them
//	the orchestrator's woken    → deciding, unless crew are on it
//	the orchestrator's run ends → where it rests
//	checks met, or accepted     → passed
type crewKind struct{}

// The phases of a step crew do.
const (
	CrewStepStarting = "starting"
	CrewStepChecking = "checking"
	CrewStepSettling = "settling"
	CrewStepPassing  = "passing"
	CrewStepDeciding = "deciding"
	CrewStepWorking  = "working"
	CrewStepYours    = "yours"
	CrewStepQueued   = "queued"
	CrewStepAsked    = "asked"
	CrewStepWaiting  = "waiting"
	CrewStepIdle     = "idle"
)

// How starting a step's crew came out (StepStarted's Text).
const (
	StartLaunched = "launched" // crew are up: Who
	StartQueued   = "queued"   // queued for you to launch
	StartAsked    = "asked"    // ws asked you first (the limit on crew started without you)
	StartFailed   = "failed"   // it couldn't: Said says why
)

// How long ws's own parts of a crew's step may take, where nothing else
// says: starting its crew, and checking it (its commands, then the
// judge). Past it, the phase is reported as overdue; starting gives way
// to where the step rests.
var (
	crewStartWithin = 15 * time.Minute
	crewCheckWithin = 30 * time.Minute
)

// Checked is a round of a step's checks as it's put to its kind: the
// round, and what's so around it that says what follows.
type Checked struct {
	Round CheckRound
	// Instance: it's of one run of a step that runs in several repos.
	Instance bool
	// MaxRounds is the most rounds that may come round unmet before it's
	// yours, and MaxKey what holds that, as the workspace's config names
	// it.
	MaxRounds int
	MaxKey    string
	// Blocked is why the step can't be passed now though nothing's
	// unmet (a review of yours still open), "" where it can.
	Blocked string
	// DoneAgain is the crew who've reported done again since the round.
	DoneAgain string
	// Running: the round's crew are still running. InTurn: and in a turn
	// begun since their done.
	Running, InTurn bool
	// Moved is how the work's changed since the checks ran, "" where it
	// hasn't.
	Moved string
	// Approved is the bundles that show its checks, where you've approved
	// every one as the work stands; nil otherwise.
	Approved []string
	// Shown is how asking you of its checks begins: which bundles show
	// them, and what approving them does.
	Shown string
	// Asked: its checks are asked of you already.
	Asked bool
	// Cant is the checks nobody could tell of, named.
	Cant string
	// Bundle is the verifier's bundle, and Worker the crew who made the
	// work a Verify step verifies ("" where there are none).
	Bundle, Worker string
}

func crewPhase(name, who string, until time.Time) StepPhase {
	switch name {
	case CrewStepStarting, CrewStepPassing:
		return StepPhase{Name: name, Yield: busyYield(until)}
	case CrewStepChecking:
		if who != "" && who != "ws" {
			return StepPhase{Name: name, Yield: agentYield(who, until)}
		}
		return StepPhase{Name: name, Yield: busyYield(until)}
	case CrewStepSettling, CrewStepWorking:
		return StepPhase{Name: name, Yield: agentYield(who, time.Time{})}
	case CrewStepDeciding:
		return StepPhase{Name: name, Yield: agentYield(RoleOrchestrator, until)}
	case CrewStepWaiting:
		return StepPhase{Name: name, Yield: outsideYield(who)}
	case CrewStepYours, CrewStepQueued, CrewStepAsked:
		return StepPhase{Name: name, Yield: askYou}
	}
	return StepPhase{Name: CrewStepIdle, Yield: askYou}
}

// crewInFlight reports whether a phase is one something's in the middle
// of: only what it's waiting for moves it.
func crewInFlight(p StepPhase) bool {
	switch p.Name {
	case CrewStepStarting, CrewStepChecking, CrewStepSettling, CrewStepPassing, CrewStepDeciding:
		return true
	}
	return false
}

// crewOn is the crew on a mission's work now: running, not briefing or
// answering, and not handed back. "" for none.
func crewOn(m *Mission) string {
	for _, c := range m.Crew {
		if c.Role == "" && c.Ended == nil && !c.HandedBack(m) {
			return c.ID
		}
	}
	return ""
}

// crewRests is where a step crew do rests, as the mission's record puts
// it: crew on it, something asked of you at it, crew queued, a question
// beside it, a wait outside; or nobody on it at all.
func crewRests(c StepCtx) StepPhase {
	m := c.M
	if id := crewOn(m); id != "" {
		return crewPhase(CrewStepWorking, id, time.Time{})
	}
	switch _, asked := m.StepTask(c.Step.N); {
	case asked:
		return crewPhase(CrewStepYours, "", time.Time{})
	case m.Dispatch != nil:
		return crewPhase(CrewStepQueued, "", time.Time{})
	case m.Asking() != nil:
		return crewPhase(CrewStepAsked, "", time.Time{})
	case m.Waiting != nil:
		return crewPhase(CrewStepWaiting, m.Waiting.Text, time.Time{})
	}
	return crewPhase(CrewStepIdle, "", time.Time{})
}

// samePhase reports whether two phases are the same place: a step said
// to be where it is stays, its time running from when it got there.
func samePhase(a, b StepPhase) bool {
	return a.Name == b.Name && a.Yield.Kind == b.Yield.Kind && a.Yield.Who == b.Yield.Who
}

// to is a Next that takes the step to p, unless it's there.
func to(was, p StepPhase) Next {
	if samePhase(was, p) {
		return Next{}
	}
	return Next{Phase: &p}
}

func (crewKind) Enter(c StepCtx) Next {
	p := crewPhase(CrewStepStarting, "", c.Now.Add(crewStartWithin))
	return Next{Phase: &p, Effects: []Effect{{Kind: EffectStartCrew}}}
}

// Adopt is the phase of a step reached before phases were kept: what the
// marks ws kept then say it's in the middle of, else where it rests.
func (crewKind) Adopt(c StepCtx) StepPhase {
	m := c.M
	switch {
	case m.Checking != nil && m.Checking.Step == c.Step.N:
		who := ""
		if m.Checking.Judging() {
			who = firstNonEmpty(m.Checking.Judge, "judge")
		}
		return crewPhase(CrewStepChecking, who, m.Checking.Until)
	case m.Launching != nil:
		return crewPhase(CrewStepStarting, "", m.Launching.Since.Add(crewStartWithin))
	case crewOn(m) != "":
	case m.Orchestrating != nil && c.Now.Before(m.Orchestrating.Until):
		return crewPhase(CrewStepDeciding, "", m.Orchestrating.Until)
	}
	return crewRests(c)
}

func (k crewKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	n := c.Step.N
	switch e.Kind {
	case StepStarted:
		switch e.Text {
		case StartLaunched:
			return Next{Phase: ptr(crewPhase(CrewStepWorking, e.Who, time.Time{}))}
		case StartQueued:
			return Next{Phase: ptr(crewPhase(CrewStepQueued, "", time.Time{}))}
		case StartAsked:
			return Next{Phase: ptr(crewPhase(CrewStepYours, "", time.Time{}))}
		}
		// It couldn't be started, and nothing's asked: without this the
		// mission would be at a step with nobody on it and no word why.
		why := strings.TrimSuffix(strings.TrimSpace(e.Said), ".")
		if why == "" {
			why = "its crew could not be started"
		}
		return Next{Phase: ptr(crewPhase(CrewStepYours, "", time.Time{})), Effects: []Effect{{Kind: EffectAsk, Verb: TaskApprove,
			Text: fmt.Sprintf("Step %d wasn't started: %s. Put that right, then go on to start it.", n, why)}}}
	case StepMoved:
		// Something around it moved. In the middle of something, it's
		// what that's waiting for that moves it; else it's where it now
		// rests.
		if crewInFlight(p) {
			return Next{}
		}
		return to(p, crewRests(c))
	case StepRestarted:
		// Starting its crew, and passing it, went with the daemon before
		// this one: it's where that left it. Its checks and the
		// orchestrator's run are run again, and it waits on them still.
		if p.Name == CrewStepStarting || p.Name == CrewStepPassing {
			return to(p, crewRests(c))
		}
	case StepSettled:
		// What it was in the middle of is over, with nothing more to
		// follow: where it rests.
		return to(p, crewRests(c))
	case StepCrewDone:
		if e.Unchecked {
			// Checked before anyone looks at it.
			return Next{Phase: ptr(crewPhase(CrewStepChecking, "", c.Now.Add(crewCheckWithin))),
				Effects: []Effect{{Kind: EffectRunChecks, Who: e.Who}}}
		}
		if p.Name == CrewStepChecking {
			return Next{} // a done reported again while it's checked: checked after
		}
		return Next{Effects: []Effect{{Kind: EffectWake, Text: "done", Who: e.Who}}}
	case StepChecked:
		if e.Checked == nil {
			return Next{}
		}
		if c.Step.Step.Type == StepVerify {
			return k.verified(c, p, *e.Checked)
		}
		return k.checked(c, p, *e.Checked)
	case StepTurnEnded:
		if e.Settles {
			// Its checks came round met while its crew were in a turn:
			// now the turn's over, it's looked at again.
			return Next{Effects: []Effect{{Kind: EffectRecheck, Who: e.Who}}}
		}
		return Next{Effects: []Effect{{Kind: EffectWake, Text: "quiet", Who: e.Who}}}
	case StepCrewEnded:
		if p.Name == CrewStepSettling && p.Yield.Who == e.Who {
			// The turn it waited on is over, with their session: looked
			// at again, as it is when a turn ends.
			return Next{Effects: []Effect{{Kind: EffectRecheck, Who: e.Who}}}
		}
		if e.Stopped {
			// Stopped by someone: theirs to say what's next.
			if crewInFlight(p) {
				return Next{}
			}
			return to(p, crewRests(c))
		}
		return Next{Effects: []Effect{{Kind: EffectWake, Text: "ended", Who: e.Who}}}
	case StepWoke:
		switch {
		case e.Taken && p.Name == CrewStepDeciding:
			// Its run's begun: until when it counts is now known.
			if p.Yield.Until.Equal(e.Until) {
				return Next{}
			}
			return Next{Phase: ptr(crewPhase(CrewStepDeciding, "", e.Until))}
		case e.Taken && (crewOn(c.M) != "" || crewInFlight(p)):
			// The orchestrator's looking, beside crew on the step or ws
			// mid-something: the step stays theirs.
			return Next{}
		case e.Taken:
			return to(p, crewPhase(CrewStepDeciding, "", e.Until))
		case e.Text == "checks" && e.Checked != nil:
			// Nobody to decide what follows unmet checks: yours.
			return k.askChecks(c, *e.Checked, "the orchestrator is not running to send back")
		case crewInFlight(p) && p.Name != CrewStepDeciding:
			return Next{}
		}
		// Nobody took it: where it rests.
		return to(p, crewRests(c))
	case StepOrchestrated:
		if p.Name != CrewStepDeciding {
			return Next{}
		}
		return to(p, crewRests(c))
	case StepUpTried:
		if e.Checked == nil {
			return Next{}
		}
		if e.OK {
			// Fresh crew a level up, started or queued: where that leaves it.
			next := to(p, crewRests(c))
			next.Said = e.Said
			return next
		}
		// The orchestrator's to say what follows: it's its from here,
		// unless it turns out it isn't there to.
		return Next{Phase: ptr(crewPhase(CrewStepDeciding, "", c.Now.Add(crewStartWithin))),
			Effects: []Effect{{Kind: EffectWake, Text: "checks", Who: e.Checked.Round.Crew, Checked: e.Checked}},
			Said:    fmt.Sprintf("step %d's checks aren't all met (%s): the orchestrator decides what follows, by the process", n, e.Checked.Round.Summary())}
	case StepToldCrew:
		if e.Checked == nil {
			return Next{}
		}
		f := *e.Checked
		if !e.OK {
			return k.askChecks(c, f, "the work changed since checks ran ("+f.Moved+")")
		}
		note := fmt.Sprintf("step %d's checks met (round %d), but the work changed since (%s): asked %s to report done again", n, f.Round.N, f.Moved, f.Round.Crew)
		next := to(p, crewPhase(CrewStepWorking, f.Round.Crew, time.Time{}))
		next.Effects, next.Said = []Effect{{Kind: EffectLog, Text: note}}, note
		return next
	case StepSentBack:
		if e.Checked == nil {
			return Next{}
		}
		f := *e.Checked
		if !e.OK {
			return k.askVerify(c, f, fmt.Sprintf("could not send the work back to %s (%s)", f.Worker, e.Text))
		}
		next := to(p, crewPhase(CrewStepWorking, f.Worker, time.Time{}))
		next.Said = fmt.Sprintf("step %d isn't verified (%s): %s", n, f.Round.Summary(), e.Said)
		return next
	case StepPassFailed:
		// ws couldn't pass it on what met its checks: yours to pass, with
		// why it couldn't, asked once.
		if e.Checked == nil {
			return to(p, crewRests(c))
		}
		f := *e.Checked
		f.Approved = nil // it was tried on that already
		switch {
		case c.Step.Step.Type == StepVerify:
			next := to(p, crewRests(c))
			next.Said = fmt.Sprintf("could not pass step %d: %s", n, e.Text)
			return next
		case p.Text != "":
			return k.askChecks(c, f, p.Text)
		case f.Asked:
			next := to(p, crewPhase(CrewStepYours, "", time.Time{}))
			next.Said = fmt.Sprintf("step %d's checks met, and ws still couldn't pass it: %s", n, e.Text)
			return next
		}
		return k.askChecks(c, f, "could not pass the step: "+e.Text)
	case StepPassed:
		return Next{Exit: &StepExit{By: e.By, Why: e.Text, Plain: true}}
	case StepAccepted:
		return Next{Exit: &StepExit{By: e.By, Why: e.Text}}
	case StepTick:
		switch {
		case p.Name == CrewStepDeciding && !p.Yield.Until.IsZero() && e.Now.After(p.Yield.Until):
			// The orchestrator's run is past the time it had: it no
			// longer counts, as its mark says.
			return to(p, crewRests(c))
		case p.Name == CrewStepStarting && !p.Yield.Until.IsZero() && e.Now.After(p.Yield.Until):
			// Starting its crew never came back (ws went while it was):
			// where that leaves it, which is yours if nobody came up.
			return to(p, crewRests(c))
		}
	case StepAnswered:
		// Your answer to what ws asked of its checks (pass it, send it
		// back) or its time (more, wrap up). Anything else isn't its to
		// act on: it's a decision, for the orchestrator.
		t := e.Task
		if t == nil || t.Verb != TaskChecks && t.Verb != TaskTime {
			return Next{}
		}
		is := func(answers ...string) bool {
			for _, a := range answers {
				if strings.EqualFold(e.Text, a) {
					return true
				}
			}
			return false
		}
		answered := func(keep bool) Effect {
			return Effect{Kind: EffectAnswered, Task: t.N, Text: e.Text, By: e.By, Keep: keep}
		}
		acted := Effect{Kind: EffectActed, By: e.By}
		switch {
		case t.Verb == TaskChecks && is(ChecksPass, CheckInGoOn):
			// Your answer's kept, and the question stays open until the
			// step has passed (which closes it): one that couldn't be
			// passed is still yours to pass, with why it couldn't.
			return Next{Effects: []Effect{answered(true)}, Exit: &StepExit{By: e.By, Why: "passed by the user, checks as they were", After: []Effect{acted}}}
		case t.Verb == TaskChecks && is(ChecksSendBack):
			return Next{Effects: []Effect{answered(false), {Kind: EffectSendBack, By: e.By}, acted}}
		case t.Verb == TaskTime && is(TimeMore):
			return Next{Effects: []Effect{answered(false), {Kind: EffectMoreTime, By: e.By}, acted}}
		case t.Verb == TaskTime && is(TimeWrapUp):
			return Next{Effects: []Effect{answered(false), {Kind: EffectWrapUp, By: e.By}, acted}}
		case is(CheckInNotYet):
			return Next{Effects: []Effect{acted}, Said: fmt.Sprintf("step %d stays yours", n)}
		}
	}
	return Next{}
}

// checked is what follows a round of a Work step's checks. All met, ws
// passes the step, unless something says the work isn't what was checked
// any more (its crew are in a turn since, or have committed since), or a
// review of yours is open. Unmet, it's the orchestrator's to say what
// follows, by the process, after a step up a level's been tried; until
// the most rounds allowed have come round, then yours. What nobody could
// tell is yours.
func (k crewKind) checked(c StepCtx, p StepPhase, f Checked) Next {
	n, round := c.Step.N, f.Round
	met := fmt.Sprintf("step %d's checks met", n)
	if f.Instance && round.Met() {
		// One run of several: done, and the step once every run is.
		return Next{Effects: []Effect{{Kind: EffectInstanceDone, Text: round.Capsule, By: "ws", Why: "checks met"}}}
	}
	if round.Met() {
		switch {
		case f.Blocked != "":
			next := to(p, crewPhase(CrewStepYours, "", time.Time{}))
			next.Said = fmt.Sprintf("%s, and it passes once the user's review is settled: %s", met, f.Blocked)
			return next
		case f.DoneAgain != "":
			return Next{Said: fmt.Sprintf("%s, and %s has reported done again since: ws checks that", met, f.DoneAgain)}
		case f.Running && f.InTurn:
			// What they're doing now isn't in what was checked: not
			// passed under them.
			note := fmt.Sprintf("%s (round %d): passes when %s's current turn ends", met, round.N, round.Crew)
			return Next{Phase: ptr(crewPhase(CrewStepSettling, round.Crew, time.Time{})), Effects: []Effect{{Kind: EffectLog, Text: note}}, Said: note}
		case f.Moved != "" && f.Running:
			text := fmt.Sprintf("Step %d's checks are met for the work as it was when you reported done, and you've committed since (%s). If what you've added is finished, report done again with a handoff (ws mission done): ws checks it again, and passes the step on that.", n, f.Moved)
			return Next{Effects: []Effect{{Kind: EffectTellCrew, Who: round.Crew, Text: text, Checked: &f}}}
		case f.Moved != "":
			return k.askChecks(c, f, "the work changed since checks ran ("+f.Moved+")")
		}
		return Next{Phase: ptr(crewPhase(CrewStepPassing, "", c.Now.Add(crewStartWithin))), Said: met,
			Exit: &StepExit{By: "ws", Why: fmt.Sprintf("checks met (round %d)", round.N), Plain: true, OrElse: &f}}
	}
	if cant := round.With(CheckCantTell); len(cant) > 0 && len(round.With(CheckUnmet)) == 0 {
		return k.askChecks(c, f, "the judge could not decide on "+f.Cant+": your call")
	}
	if round.N >= f.MaxRounds {
		return k.askChecks(c, f, fmt.Sprintf("%d %s unmet, the most allowed (%s)", round.N, pluralOf(round.N, "round"), f.MaxKey))
	}
	return Next{Effects: []Effect{{Kind: EffectStepUp, Checked: &f}}}
}

// askChecks makes a Work step yours, its checks not all met: pass it as
// it is, send it back to its crew with what's unmet, or say what to do.
// Where you've approved every bundle that shows them already, and the
// work is as it was then, that's your say: it's passed for you.
func (crewKind) askChecks(c StepCtx, f Checked, why string) Next {
	n, round := c.Step.N, f.Round
	if len(f.Approved) > 0 {
		p := crewPhase(CrewStepPassing, "", c.Now.Add(crewStartWithin))
		p.Text = why // asked with, if it can't be passed on that
		return Next{Phase: &p, Exit: &StepExit{By: "you", Plain: true, OrElse: &f,
			Why: fmt.Sprintf("you approved %s (round %d: %s)", strings.Join(f.Approved, ", "), round.N, round.Summary())}}
	}
	text := fmt.Sprintf("Step %d's checks, round %d: %s. %s. %sass as is, send back to %s with what's unmet, or say what to do.", n, round.N, round.Summary(), upperFirst(why), f.Shown, round.Crew)
	return Next{Phase: ptr(crewPhase(CrewStepYours, "", time.Time{})),
		Effects: []Effect{{Kind: EffectAsk, Verb: TaskChecks, Text: text, Options: []string{ChecksPass, ChecksSendBack}}},
		Said:    fmt.Sprintf("step %d's checks aren't all met (%s): it's the user's, as %s", n, round.Summary(), why)}
}

// verified is what follows a round of a Verify step: nothing unmet, ws
// passes the step (what's left for you is yours when you look at the
// bundle); something unmet, the work goes back to the crew who made it,
// until the most rounds allowed have come round, or there's nobody to
// send it to, and then it's yours.
func (k crewKind) verified(c StepCtx, p StepPhase, f Checked) Next {
	n, round := c.Step.N, f.Round
	shown := "the verifier's bundle"
	if f.Bundle != "" {
		shown = f.Bundle
	}
	if len(round.With(CheckUnmet)) == 0 {
		if f.Blocked != "" {
			next := to(p, crewPhase(CrewStepYours, "", time.Time{}))
			next.Said = fmt.Sprintf("step %d is verified, and passes once the user's review is settled: %s", n, f.Blocked)
			return next
		}
		return Next{Phase: ptr(crewPhase(CrewStepPassing, "", c.Now.Add(crewStartWithin))),
			Said: fmt.Sprintf("step %d is verified: %s", n, round.Summary()),
			Exit: &StepExit{By: "ws", Why: fmt.Sprintf("verified by %s (%s)", shown, round.Summary()), Plain: true, OrElse: &f}}
	}
	switch {
	case f.Worker == "":
		return k.askVerify(c, f, "no crew in "+round.Capsule+" to send the work back to")
	case round.N >= f.MaxRounds:
		return k.askVerify(c, f, fmt.Sprintf("%d %s unmet, the most allowed (%s)", round.N, pluralOf(round.N, "round"), f.MaxKey))
	}
	return Next{Effects: []Effect{{Kind: EffectSendBackWork, Who: f.Worker, Checked: &f}}}
}

// askVerify makes a Verify step yours, its work not verified: pass it as
// it is, send the work back with what's unmet, or say what to do.
func (crewKind) askVerify(c StepCtx, f Checked, why string) Next {
	n, round := c.Step.N, f.Round
	shown := "the verifier's bundle"
	if f.Bundle != "" {
		shown = f.Bundle
	}
	text := fmt.Sprintf("Step %d verification, round %d (%s): %s. %s. Pass as is, send back with what's unmet, or say what to do.", n, round.N, shown, round.Summary(), upperFirst(why))
	return Next{Phase: ptr(crewPhase(CrewStepYours, "", time.Time{})),
		Effects: []Effect{{Kind: EffectAsk, Verb: TaskChecks, Text: text, Options: []string{ChecksPass, ChecksSendBack}}},
		Said:    fmt.Sprintf("step %d isn't verified (%s): it's the user's, as %s", n, round.Summary(), why)}
}

func ptr[T any](v T) *T { return &v }

func pluralOf(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
