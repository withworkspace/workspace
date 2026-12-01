package mission

import (
	"fmt"
	"strings"
	"time"
)

// Wait, as a machine (wait.go says what a Wait is). Its phases:
//
//	to-do       on you: something you do yourself, and mark done
//	watching    on someone else, with checks ws looks at until they're met
//	waiting     on someone else, with none: passed when someone says so
//	happened    waiting, and it looks to have happened (all the mission's
//	            work merged), or has waited a while (StaleWait): yours to say
//	confirming  you marked it done, and ws is looking at its checks first
//
// and what moves it between them:
//
//	a look, met                 → passed, by ws (confirming: by you)
//	a look, unmet               → stays (confirming → to-do, asked again)
//	marked done, watched        → confirming, and ws looks
//	marked done, not watched    → passed, by whoever said
//	passed as is, or accepted   → passed
//	time, at waiting            → happened, once it's stale or all's landed
//	time, at confirming too long → ws looks again (the look was lost)
type waitKind struct{}

// The phases of a Wait.
const (
	WaitToDo       = "to-do"
	WaitWatching   = "watching"
	WaitWaiting    = "waiting"
	WaitHappened   = "happened"
	WaitLooking    = "looking"
	WaitConfirming = "confirming"
)

// confirmWithin is how long ws's look at a Wait you marked done may take
// before it's taken as lost, and looked at again.
var confirmWithin = 5 * time.Minute

func (waitKind) Enter(c StepCtx) Next {
	st := c.Step
	on := strings.TrimPrefix(WaitsOnWords(st), "waits")
	watched := ""
	if st.Step.Watched() {
		watched = fmt.Sprintf("Workspace watches (%s) and passes the step once it happens", WaitCommands(st))
	}
	p := waitRests(st)
	if st.Step.WaitOnYou() {
		text := fmt.Sprintf("%sStep %d is yours to do: %s", c.Done, st.N, sentenceOf(st.Plain()))
		if c.Left != "" {
			text += " " + c.Left
		}
		said := fmt.Sprintf("step %d waits for the user to mark done", st.N)
		if watched != "" {
			text += " " + watched + "; or mark done to check now."
			said = fmt.Sprintf("step %d waits for the user; %s", st.N, watched)
		} else {
			text += " Mark done once it has happened, with anything the next crew should know (Done: tagged v1.4.0)."
		}
		return Next{Phase: &p, Said: said, Effects: []Effect{
			{Kind: EffectWatch},
			{Kind: EffectAsk, Verb: TaskDo, Text: text, Options: []string{WaitDone}},
		}}
	}
	said := fmt.Sprintf("step %d waits%s, unwatched: passes when marked done (or ws mission accept, once it has happened)", st.N, on)
	if watched != "" {
		said = fmt.Sprintf("step %d waits%s: %s", st.N, on, watched)
	}
	return Next{Phase: &p, Said: said, Effects: []Effect{{Kind: EffectWatch}}}
}

// waitRests is the phase a Wait rests in, by who it's on and whether it's
// watched.
func waitRests(st StageState) StepPhase {
	switch {
	case st.Step.WaitOnYou():
		return StepPhase{Name: WaitToDo, Yield: doYou}
	case st.Step.Watched():
		return StepPhase{Name: WaitWatching, Yield: outsideYield(waitsOnWhom(*st.Step))}
	}
	return StepPhase{Name: WaitWaiting, Yield: outsideYield(waitsOnWhom(*st.Step))}
}

func (waitKind) Adopt(c StepCtx) StepPhase {
	p := waitRests(c.Step)
	if w := c.Step.Watch(); w != nil {
		p.Since = w.Since
	}
	if _, asked := c.M.StepTask(c.Step.N); asked {
		// Asked of you at it, whoever it's on: it's yours.
		p.Name, p.Yield = WaitToDo, doYou
	}
	return p
}

func (waitKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	st := c.Step
	if e.Kind == StepAnswered {
		// Your answer to what it asked of you: Done marks it done, Pass it
		// passes it as it is. Anything else isn't its to act on.
		if e.Task == nil || e.Task.Verb != TaskDo {
			return Next{}
		}
		if _, done := SaysDone(e.Text); done {
			e.Kind = StepMarkedDone
		} else if strings.EqualFold(e.Text, ChecksPass) {
			e.Kind = StepPassedAsIs
		}
	}
	switch e.Kind {
	case StepLookAsked:
		// You asked for a look now, and ws is looking (its commands may
		// take a minute each): ws's until what it finds is in.
		if p.Name == WaitConfirming || p.Name == WaitLooking || !st.Step.Watched() {
			return Next{}
		}
		looking := StepPhase{Name: WaitLooking, Yield: busyYield(c.Now.Add(confirmWithin)), By: e.By}
		return Next{Phase: &looking}
	case StepLooked:
		met := len(e.Results) > 0
		for _, r := range e.Results {
			met = met && r.Result == CheckMet
		}
		if p.Name == WaitLooking && !met {
			// The look you asked for found it not there yet: where it
			// rested, and yours with why if it can't be looked at.
			rest := (waitKind{}).Adopt(c)
			if cant := cantTell(e.Results); cant != "" && rest.Name == WaitWatching {
				rest = StepPhase{Name: WaitToDo, Yield: doYou}
				return Next{Phase: &rest, Effects: []Effect{{Kind: EffectAsk, Verb: TaskDo, Options: []string{WaitDone, ChecksPass},
					Text: fmt.Sprintf("Step %d is watched, and ws can't look at what it watches for: %s. Mark done once it has happened, or pass as is.", st.N, cant)}}}
			}
			return Next{Phase: &rest}
		}
		if p.Name == WaitConfirming {
			// You marked it done, and ws looked first.
			note, _ := SaysDone(p.Text)
			if !met {
				rest := StepPhase{Name: WaitToDo, Yield: doYou}
				next := Next{Phase: &rest, Said: fmt.Sprintf("checks not met yet (%s): step %d stays yours, still watching", e.Text, st.N)}
				if note != "" {
					next.Effects = append(next.Effects, Effect{Kind: EffectNote, Text: note, By: p.By})
				}
				next.Effects = append(next.Effects,
					Effect{Kind: EffectAsk, Verb: TaskDo, Options: []string{WaitDone, ChecksPass},
						Text: fmt.Sprintf("Step %d marked done, but checks not met yet: %s. Still watching; mark done again to check now, or pass as is.", st.N, e.Text)},
					Effect{Kind: EffectActed, By: p.By})
				return next
			}
			return waitPassed(p.By, "marked done by the user, and "+WaitCommands(st)+" "+metWord(st), p.Text, note, "marked done")
		}
		if met {
			return Next{Exit: &StepExit{By: "ws", Why: "happened: " + WaitCommands(st) + " " + metWord(st), Settled: "wait over"}}
		}
		if cant := cantTell(e.Results); cant != "" && p.Name == WaitWatching {
			// What it watches for can't be looked at (its command won't
			// run at all): watching would wait on it for ever, with
			// nothing said. Yours, with why; ws goes on looking, and
			// passes it if a look comes to find it met.
			rest := StepPhase{Name: WaitToDo, Yield: doYou}
			return Next{Phase: &rest, Effects: []Effect{{Kind: EffectAsk, Verb: TaskDo, Options: []string{WaitDone, ChecksPass},
				Text: fmt.Sprintf("Step %d is watched, and ws can't look at what it watches for: %s. Mark done once it has happened, or pass as is.", st.N, cant)}}}
		}
		return Next{}
	case StepMarkedDone:
		note, _ := SaysDone(e.Text)
		if st.Step.Watched() {
			busy := StepPhase{Name: WaitConfirming, Yield: busyYield(c.Now.Add(confirmWithin)), By: e.By, Text: e.Text}
			return Next{Phase: &busy, Effects: []Effect{{Kind: EffectLook}}}
		}
		return waitPassed(e.By, "marked done by the user", e.Text, note, "marked done")
	case StepPassedAsIs:
		return waitPassed(e.By, "passed by the user, checks as they were", e.Text, "", "marked done")
	case StepAccepted:
		x := &StepExit{By: e.By, Why: e.Text, Settled: "marked done"}
		if e.By == "you" && e.Text != "" {
			x.After = []Effect{{Kind: EffectNote, Text: e.Text, By: e.By}}
		}
		return Next{Exit: x}
	case StepRestarted:
		if p.Name == WaitLooking {
			// The look you asked for went with the daemon before this
			// one: where it rested.
			return Next{Phase: ptr((waitKind{}).Adopt(c))}
		}
		if p.Name == WaitConfirming {
			// The look it waits on went with the daemon before this one:
			// look again.
			again := p
			again.Yield, again.Since = busyYield(c.Now.Add(confirmWithin)), time.Time{}
			return Next{Phase: &again, Effects: []Effect{{Kind: EffectLook}}}
		}
	case StepTick:
		switch {
		case p.Name == WaitWaiting && (e.Landed || !p.Since.IsZero() && e.Now.Sub(p.Since) >= StaleWait):
			yours := StepPhase{Name: WaitHappened, Yield: askYou, Since: p.Since}
			return Next{Phase: &yours}
		case p.Name == WaitLooking && e.Now.After(p.Yield.Until):
			return Next{Phase: ptr((waitKind{}).Adopt(c))}
		case p.Name == WaitConfirming && e.Now.After(p.Yield.Until):
			// The look it waits on was lost (ws went while it ran): look
			// again, with as long to do it.
			again := p
			again.Yield, again.Since = busyYield(e.Now.Add(confirmWithin)), time.Time{}
			return Next{Phase: &again, Effects: []Effect{{Kind: EffectLook}}}
		}
	}
	return Next{}
}

// cantTell is the first of a look's results that couldn't be told (a
// command that couldn't be run), as its check and why: "" for none.
func cantTell(results []CheckResult) string {
	for _, r := range results {
		if r.Result == CheckCantTell {
			return fmt.Sprintf("%s (%s)", firstLine(r.Check, 120), firstLine(r.Evidence, 160))
		}
	}
	return ""
}

// waitPassed is a Wait passed by someone's say: its task answered with
// what they said, and what they said they did kept.
func waitPassed(by, why, answer, note, settled string) Next {
	next := Next{Effects: []Effect{{Kind: EffectAnswered, Text: answer, By: by}}}
	if note != "" {
		why += ": " + oneLineOf(note)
		next.Effects = append(next.Effects, Effect{Kind: EffectNote, Text: note, By: by})
	}
	next.Exit = &StepExit{By: by, Why: why, Settled: settled}
	return next
}

// WaitsOnWords is who a Wait step waits on, as a sentence says it: "waits
// on npm", or "waits" for one that doesn't say.
func WaitsOnWords(st StageState) string {
	switch s := st.Step; {
	case s.Who == WhoOutside && s.Whom != "":
		return "waits on " + s.Whom
	case s.Who == WhoCI:
		return "waits on " + s.WhoSays()
	case s.Who == WhoYou:
		return "waits on the user"
	}
	return "waits"
}

// WaitCommands is a Wait step's checks, as a sentence names them.
func WaitCommands(st StageState) string {
	var out []string
	for _, c := range st.Step.Checks {
		if c.Heard() {
			out = append(out, "`"+c.Until+"`")
			continue
		}
		out = append(out, "`"+c.Command+"`")
	}
	return strings.Join(out, ", ")
}

func metWord(st StageState) string {
	if len(st.Step.Checks) == 1 {
		return "is met"
	}
	return "are met"
}
