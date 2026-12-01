package mission

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Work and Verify, as a machine: the steps crew do. A step of theirs is
// where the mission's record puts it (crewRests), in every write of that
// record:
//
//	checking  its crew reported done, and its checks haven't been run on
//	          that yet: ws runs them, or the judge reads them
//	starting  ws is starting its crew
//	working   crew are on it
//	deciding  the orchestrator's run is under way, with nobody on it
//	yours     ws asked you something at it (its checks, its time, going on)
//	queued    crew are queued for you to launch
//	asked     a question's open beside it, for you
//	waiting   it waits on something outside, as the orchestrator said
//	idle      nobody's on it, and nothing's asked: yours to start again
//
// but for two it's in the middle of, which only what they wait on ends:
//
//	settling  its checks are met, and it passes once its crew's turn ends
//	passing   ws is passing it
//
// What its kind decides is what follows what happens at it:
//
//	reached                     → ws starts its crew; where it couldn't,
//	                              you're asked, with why
//	crew report done            → its checks are run, where there's
//	                              something to check; else the
//	                              orchestrator's woken
//	a round of checks           → by what it came to (checked, verified)
//	its crew's turn ends        → settling: looked at again; else the
//	                              orchestrator's woken, where it's its
//	its crew's session ends     → settling: looked at again; else the
//	                              orchestrator's woken, unless you stopped
//	                              them
//	nobody took unmet checks    → yours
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
	CrewStepNeedsYou = "needs-you"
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

// crewStartWithin is how long starting a step's crew, or passing it, may
// take: past it, the phase is reported as overdue, and passing gives way
// to where the step rests. (Checking has its checks' own limits, and the
// orchestrator's run its own, kept with their marks.)
var crewStartWithin = 15 * time.Minute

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
// of that the mission's record doesn't say: only what it's waiting for
// ends it.
func crewInFlight(p StepPhase) bool {
	return p.Name == CrewStepSettling || p.Name == CrewStepPassing
}

// crewStands is how the crew on a mission's work stand at now, as its
// record has them: whose turn it is (the first of them working, starting,
// or waiting on work of their own), and how the first of them who wait on
// you do (a question of theirs, a permission, a turn that ended with
// nothing said of it). It's what the court shows of each (Snapshot.Crew,
// with no viewer of their terminals), so a step is where its crew are
// shown to be. in, where given, is the capsules to look in.
func crewStands(m *Mission, now time.Time, in ...string) (working string, you *Yield) {
	s := Snapshot{M: m, Now: now}
	asks, permission, quiet := false, false, false
	for _, c := range m.Crew {
		if c.Role != "" || !c.onIt(m) || len(in) > 0 && !slices.Contains(in, c.Capsule) {
			continue
		}
		switch st, _ := s.Crew(c); st {
		case CrewAsks:
			asks = true
		case CrewPermission:
			permission = true
		case CrewWaiting:
			if s.orchestrating() && c.Status == "" && !c.Conversing {
				continue // the orchestrator's looking at their turn first
			}
			if _, ok := c.OwnWork(now); ok {
				working = firstNonEmpty(working, c.ID)
				continue
			}
			quiet = true
		default:
			working = firstNonEmpty(working, c.ID)
		}
	}
	switch {
	case asks || quiet && !permission:
		return working, &askYou
	case permission:
		return working, &doYou
	}
	return working, nil
}

// onIt reports whether crew are on the mission's work now, as its record
// has them: their session's open, and they haven't handed back. Crew
// who've reported done and are at it again since (you're talking to them,
// or they're in a turn begun after it) are on it: what they're doing now
// isn't in what they handed back. It's what the court shows of them too
// (Snapshot.Crew), but for what only a viewer of their terminals knows.
func (c Crew) onIt(m *Mission) bool {
	return c.Ended == nil && !(c.HandedBack(m) && !c.Conversing && !c.InTurnSinceDone())
}

// crewRests is where a step crew do is, as the mission's record puts it,
// the most pressing of what's so, as its headlines are ordered: something
// asked of you at it, its crew waiting on you, a done of its crew's not
// checked yet, ws starting crew, crew on it, the orchestrator's run under
// way, crew queued, a question beside it, a wait outside; or nobody on it
// at all.
func crewRests(c StepCtx) StepPhase {
	m := c.M
	if _, asked := m.StepTask(c.Step.N); asked {
		// What ws asked you at it comes first, whoever else is at it:
		// its time ran out while its crew work, its checks came round
		// unmet. It's yours, as its headline is.
		return crewPhase(CrewStepYours, "", time.Time{})
	}
	on, you := crewStands(m, c.Now)
	if you != nil {
		// Its crew wait on you, whatever else is under way: it's yours,
		// as their headline is.
		return StepPhase{Name: CrewStepNeedsYou, Yield: *you}
	}
	if st, _, ok := m.UncheckedDone(""); ok && st.N == c.Step.N {
		who, until := "", time.Time{}
		if k := m.Checking; k != nil && k.Step == c.Step.N {
			until = k.Until
			if k.Judging() {
				who = firstNonEmpty(k.Judge, "judge")
			}
		}
		return crewPhase(CrewStepChecking, who, until)
	}
	if l := m.Launching; l != nil {
		return crewPhase(CrewStepStarting, "", l.Since.Add(crewStartWithin))
	}
	if on != "" {
		return crewPhase(CrewStepWorking, on, time.Time{})
	}
	if r := m.Orchestrating; r != nil && c.Now.Before(r.Until) {
		return crewPhase(CrewStepDeciding, "", r.Until)
	}
	switch {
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

// Adopt is the phase of a step that's begun with none kept: where its
// record puts it.
func (crewKind) Adopt(c StepCtx) StepPhase { return crewRests(c) }

func (k crewKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	n := c.Step.N
	switch e.Kind {
	case StepStarted:
		if e.Text != StartFailed {
			// Its crew are up, queued, or you were asked first: where
			// that leaves it.
			return to(p, crewRests(c))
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
		switch p.Name {
		case CrewStepSettling:
			// Its crew's sessions went with the daemon before this one,
			// and with them the turn it waited on: looked at again.
			return Next{Effects: []Effect{{Kind: EffectRecheck, Who: p.Yield.Who}}}
		case CrewStepPassing:
			// Passing it went with the daemon before this one.
			return to(p, crewRests(c))
		}
	case StepSettled:
		// What it was in the middle of is over, with nothing more to
		// follow: where it rests.
		return to(p, crewRests(c))
	case StepCrewDone:
		if e.Unchecked {
			// Checked before anyone looks at it.
			return Next{Phase: phaseTo(p, crewRests(c)), Effects: []Effect{{Kind: EffectRunChecks, Who: e.Who}}}
		}
		if k := c.M.Checking; p.Name == CrewStepChecking || k != nil && k.Step == n {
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
	case StepChecksFailed:
		// ws couldn't check it, and nothing's running that will: without
		// this it would read as being checked for as long as its crew's
		// done stood. Yours, with why: to have it checked again, or pass
		// it as it is.
		why := strings.TrimSuffix(strings.TrimSpace(e.Text), ".")
		return Next{Phase: ptr(crewPhase(CrewStepYours, "", time.Time{})), Effects: []Effect{{Kind: EffectAsk, Verb: TaskChecks, Options: []string{ChecksAgain, ChecksPass},
			Text: fmt.Sprintf("Step %d's checks couldn't be run: %s. Check it again, or pass it as it is.", n, why)}}}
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
			return Next{} // stopped by someone: theirs to say what's next
		}
		return Next{Effects: []Effect{{Kind: EffectWake, Text: "ended", Who: e.Who}}}
	case StepWoke:
		if e.Text == "checks" && e.Checked != nil {
			// Nobody to decide what follows unmet checks: yours.
			return k.askChecks(c, *e.Checked, "the orchestrator is not running to send back")
		}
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
		// The orchestrator's to say what follows, unless it turns out it
		// isn't there to.
		return Next{Phase: phaseTo(p, crewRests(c)),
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
		case p.Name == CrewStepPassing && !p.Yield.Until.IsZero() && e.Now.After(p.Yield.Until):
			// Passing it never came back (ws went while it was).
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
		case t.Verb == TaskChecks && is(ChecksAgain):
			// Checked again, where there's a done of its crew's still to
			// check: what the checks come to says what follows.
			if _, id, ok := c.M.UncheckedDone(""); ok {
				return Next{Effects: []Effect{answered(false), {Kind: EffectRunChecks, Who: id}, acted}}
			}
			return Next{Effects: []Effect{acted}, Said: fmt.Sprintf("step %d has nothing to check: its crew report done to have it checked", n)}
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

// phaseTo is the phase to keep to take a step from was to p: nil where
// it's there.
func phaseTo(was, p StepPhase) *StepPhase {
	if samePhase(was, p) {
		return nil
	}
	return &p
}

func pluralOf(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
