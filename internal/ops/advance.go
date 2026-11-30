package ops

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/withworkspace/workspace/internal/execlog"
	"github.com/withworkspace/workspace/internal/mission"
)

// A step whose kind is a machine (mission.StepKind) is moved by events:
// everything that happens at it (it's reached, ws looked at its checks,
// you marked it done, time passed) is put to its kind, which says the
// phase it's now in, what ws is to do, and whether it's passed. advance
// is the one way in: it keeps the phase on the step's record, does what
// the kind asked for, and where that comes to another event (a look's
// results), puts that to the kind too, until nothing more follows.
//
// Every kind of a plan's step is a machine (mission.KindOf), and a step
// that waits for a call to start is one while it's held (mission.KindFor).
// Three say what follows each event themselves, as a table: Wait, a step
// that's yours (Review, Decide, Land) and Plan. The others (Open Pull
// Request, Work, Verify, held) keep where the step stands as ws's own
// code moves it (stand, stood), and pass it. A brief's stage, with no
// plan, isn't one: it's started and accepted as before.

// Advanced is what an event at a step came to.
type Advanced struct {
	// Said is what happened, in words: what the kind said of where the
	// step now stands, or with the step passed, what ws did next.
	Said string
	// Passed: the step was passed.
	Passed bool
	// Accepted is the step as accepted, when someone's say passed it.
	Accepted Accepted
	// Results is what ws's look at its checks came to, when the event
	// had it look.
	Results []mission.CheckResult
	// Handled: the step's kind had something to say of the event. An
	// answer that wasn't its to act on is answered as any other.
	Handled bool
}

// errStepMoved is an event for a step the mission isn't at any more, or
// whose kind isn't a machine.
var errStepMoved = errors.New("the mission isn't at that step")

// machineStep is the step the mission is at, with its kind and the phase
// it's in, when its kind is a machine (held, while it waits for someone's
// call to start). kept is the epoch of the phase
// its record keeps: 0 for a step reached before phases were kept, whose
// phase is as its kind adopts it.
func (w *Workspace) machineStep(slug string) (m *mission.Mission, st mission.StageState, kind mission.StepKind, p mission.StepPhase, kept int, ok bool) {
	m, err := w.Missions.Load(slug)
	if err != nil {
		return nil, st, nil, p, 0, false
	}
	st, at := currentStep(w.Missions, m)
	if !at {
		return m, st, nil, p, 0, false
	}
	kind, is := mission.KindFor(st)
	if !is {
		return m, st, nil, p, 0, false
	}
	if kept := st.Phase(); kept != nil {
		return m, st, kind, *kept, kept.Epoch, true
	}
	return m, st, kind, kind.Adopt(w.stepCtx(m, st)), 0, true
}

// stepCtx is what a kind reads of step st as an event reaches it.
func (w *Workspace) stepCtx(m *mission.Mission, st mission.StageState) mission.StepCtx {
	c := mission.StepCtx{M: m, Step: st, Now: w.now(), OrchestratorOn: w.Config().OrchestratorEnabled()}
	c.Stand, c.StandWho, c.StandUntil = w.stand(m, st)
	return c
}

// stand is where step st stands, as the mission's records show it, for a
// kind whose phase follows what ws does at it: an Open Pull Request step
// (prStand), and a step crew do (crewStand). "" for any other.
func (w *Workspace) stand(m *mission.Mission, st mission.StageState) (stand, who string, until time.Time) {
	if st.Held() {
		// Whose call it is to start it: the orchestrator's while it's
		// looking, else yours.
		if r := m.Orchestrating; r != nil && w.now().Before(r.Until) {
			return mission.HeldDeciding, "", r.Until
		}
		return mission.HeldYours, "", time.Time{}
	}
	switch st.Step.Type {
	case mission.StepOpenPR:
		stand, who = w.prStand(m, st)
	case mission.StepWork, mission.StepVerify:
		return w.crewStand(m, st)
	}
	return stand, who, until
}

// crewStand is where a step crew do stands, as the mission's records show
// it, the most telling of what's so: ws checking it, starting its crew,
// crew at work, the orchestrator looking, crew waiting on you, something
// asked of you at it, crew queued, a question beside it, a wait outside;
// or nobody on it at all (mission.CrewStepIdle). who is who's at it, and
// until when their turn must be over by, where something says.
func (w *Workspace) crewStand(m *mission.Mission, st mission.StageState) (stand, who string, until time.Time) {
	now := w.now()
	brief, _ := w.Missions.ReadBrief(m.Slug)
	if cur, _, ok := m.UncheckedDone(brief); ok && cur.N == st.N {
		if c := m.Checking; c != nil && c.Step == st.N {
			if c.Judging() {
				return mission.CrewStepChecking, firstNonEmpty(c.Judge, "judge"), c.Until
			}
			return mission.CrewStepChecking, "", c.Until
		}
		return mission.CrewStepChecking, "", time.Time{}
	}
	if m.Launching != nil {
		return mission.CrewStepStarting, "", time.Time{}
	}
	snap := mission.Snapshot{M: m, Now: now}
	waits := ""
	for _, c := range m.Crew {
		if c.Role == mission.RoleBriefing {
			continue
		}
		switch state, _ := snap.Crew(c); state {
		case mission.CrewWorking:
			return mission.CrewStepWorking, c.ID, time.Time{}
		case mission.CrewStarting:
			stand, who = mission.CrewStepStarting, c.ID
		case mission.CrewAsks, mission.CrewPermission, mission.CrewWaiting:
			waits = c.ID
		}
	}
	if stand != "" {
		return stand, who, time.Time{}
	}
	if r := m.Orchestrating; r != nil && now.Before(r.Until) {
		return mission.CrewStepDeciding, "", r.Until
	}
	switch _, asked := m.StepTask(st.N); {
	case waits != "":
		return mission.CrewStepCrew, waits, time.Time{}
	case asked:
		return mission.CrewStepYours, "", time.Time{}
	case m.Dispatch != nil:
		return mission.CrewStepQueued, "", time.Time{}
	case m.Asking() != nil:
		return mission.CrewStepAsked, "", time.Time{}
	case m.Waiting != nil:
		return mission.CrewStepWaiting, m.Waiting.Text, time.Time{}
	}
	return mission.CrewStepIdle, "", time.Time{}
}

// prStand is where the Open Pull Request step st stands, as the mission's
// records show it: asked of you, being written, crew at work in its
// capsule, or as its pull request was last seen (mission.PRStandOf), the
// most pressing of several. "" when none of those: nothing's open, and
// nothing says why. who is the crew at work.
func (w *Workspace) prStand(m *mission.Mission, st mission.StageState) (stand, who string) {
	if _, asked := m.StepTask(st.N); asked {
		return mission.PRStepYours, ""
	}
	for _, p := range m.WritingPRs {
		if p.Step == st.N {
			return mission.PRStepWriting, ""
		}
	}
	capsules := w.stepCapsules(m, st)
	for _, c := range m.Crew {
		if slices.Contains(capsules, c.Capsule) && c.Role == "" && c.Ended == nil && !c.HandedBack(m) {
			return mission.PRStepCrew, c.ID
		}
	}
	rank := []string{mission.PRStepRed, mission.PRStepReady, mission.PRStepAsking, mission.PRStepOpen}
	for _, capsule := range capsules {
		seen := seenOf(m, capsule)
		if seen == nil || seen.Number == 0 || seen.Merged || seen.Closed {
			continue
		}
		at := mission.PRStandOf(*seen)
		if stand == "" || slices.Index(rank, at) < slices.Index(rank, stand) {
			stand = at
		}
	}
	return stand, ""
}

// stood says where the step the mission is at now stands, to its kind,
// for a kind whose phase follows what ws does at it (stand): after ws has
// opened its pull request or read what GitHub says of it, started its
// crew, checked it, had the orchestrator look, or been told something by
// its crew.
func (w *Workspace) stood(slug string) {
	m, st, _, _, _, ok := w.machineStep(slug)
	if !ok {
		return
	}
	switch {
	case st.Held():
	case st.Step.Type == mission.StepOpenPR, st.Step.Type == mission.StepWork, st.Step.Type == mission.StepVerify:
	default:
		return
	}
	stand, who, until := w.stand(m, st)
	_, err := w.advance(slug, st.N, mission.StepEvent{Kind: mission.StepStood, Text: stand, By: who, Until: until}, AsWS)
	w.stepFailed(slug, st.N, "keep where it stands at", err)
}

// Stood is stood, for what moves a mission from outside ops (the daemon,
// as crew's sessions end).
func (w *Workspace) Stood(slug string) { w.stood(slug) }

// enterCtx is what a kind reads of step st as the mission reaches it: what
// stepCtx has, and what only its first words need (what the crew before
// left, what a review looks at, where a capsule to land is).
func (w *Workspace) enterCtx(m *mission.Mission, done string, st mission.StageState) mission.StepCtx {
	c := w.stepCtx(m, st)
	c.Done = done
	switch st.Step.Type {
	case mission.StepWait:
		if st.Step.WaitOnYou() {
			c.Left = w.leftBefore(m)
		}
	case mission.StepReview:
		c.Look = w.reviewHere(m, st.N) + " " + w.reviewWhat(m, st.N)
	case mission.StepLand:
		c.Capsule, _ = w.stepCapsule(m, st)
	}
	return c
}

// enterStep is the mission reaching step st, whose kind is a machine: the
// phase it begins in is kept, and what its kind asks for is done. It says
// what it did.
func (w *Workspace) enterStep(m *mission.Mission, done string, st mission.StageState) string {
	if _, ok := mission.KindFor(st); !ok {
		return ""
	}
	facts := w.enterCtx(m, done, st)
	var next mission.Next
	err := w.Missions.AtStep(m.Slug, st.N, func(m *mission.Mission, at mission.StageState) (*mission.StepPhase, error) {
		kind, ok := mission.KindFor(at)
		if !ok {
			return nil, mission.ErrStageMoved
		}
		c := facts
		c.M, c.Step = m, at
		next, st = kind.Enter(c), at
		return next.Phase, nil
	})
	switch {
	case errors.Is(err, mission.ErrStageMoved):
		return fmt.Sprintf("step %d was passed as it was reached", st.N)
	case err != nil:
		return fmt.Sprintf("could not begin step %d: %v", st.N, err)
	}
	var out Advanced
	follows, err := w.follow(m.Slug, st, next, &out)
	if err != nil {
		return err.Error()
	}
	if follows != nil {
		// What reaching it came to (the planner asked, or not): its
		// kind's to say what that means.
		adv, err := w.advance(m.Slug, st.N, *follows, AsWS)
		if err != nil && !errors.Is(err, errStepMoved) {
			return err.Error()
		}
		if adv.Said != "" {
			out.Said = adv.Said
		}
	}
	return out.Said
}

// errUnhandled is an answer the step's kind had nothing to say of.
var errUnhandled = errors.New("not the kind's to act on")

// advance puts an event at step n to its kind, for by, and follows what
// comes of it. What the kind decides, it decides on the step as it stands
// in the same write that keeps its phase (mission.Store.AtStep): nothing
// else moves the step between the two, so no event is lost to another's.
// errStepMoved where the mission isn't at step n (it's been passed
// meanwhile), or its kind isn't a machine; an event made for a phase the
// step has since left (Epoch) is dropped, and comes to nothing.
func (w *Workspace) advance(slug string, n int, e mission.StepEvent, by Actor) (Advanced, error) {
	var out Advanced
	if e.By == "" {
		e.By = by.By()
	}
	// An event's effects may come to another (a look's results), a few
	// deep at most.
	for range 4 {
		if e.Now.IsZero() {
			e.Now = w.now()
		}
		// What the kind reads of the workspace is read before the write:
		// it's what's so around the step, not the step itself.
		m, st, _, _, _, ok := w.machineStep(slug)
		if !ok || st.N != n {
			return out, errStepMoved
		}
		facts := w.stepCtx(m, st)
		var next mission.Next
		err := w.Missions.AtStep(slug, n, func(m *mission.Mission, at mission.StageState) (*mission.StepPhase, error) {
			kind, ok := mission.KindFor(at)
			if !ok {
				return nil, mission.ErrStageMoved
			}
			c := facts
			c.M, c.Step = m, at
			p, kept := kind.Adopt(c), 0
			if k := at.Phase(); k != nil {
				p, kept = *k, k.Epoch
			}
			if e.Epoch != 0 && e.Epoch != kept {
				return nil, mission.ErrNotForPhase
			}
			next, st = kind.On(c, p, e), at
			if next.Unhandled() && e.Kind == mission.StepAnswered {
				return nil, errUnhandled
			}
			if kept == 0 && next.Phase == nil && next.Exit == nil {
				// Reached before phases were kept, and staying where its
				// kind adopted it: that's kept from now.
				next.Phase = &p
			}
			return next.Phase, nil
		})
		switch {
		case errors.Is(err, mission.ErrStageMoved):
			return out, errStepMoved
		case errors.Is(err, mission.ErrNotForPhase), errors.Is(err, errUnhandled):
			return out, nil
		case err != nil:
			return out, wrap(err)
		}
		out.Handled = true
		follows, err := w.follow(slug, st, next, &out)
		if err != nil || follows == nil {
			return out, err
		}
		e = *follows
		if e.By == "" {
			e.By = by.By()
		}
	}
	return out, nil
}

// follow does what a kind said follows, its phase kept already: each
// thing asked for, and passing the step where it's leaving. It gives back
// the event that came of what it did, if one did.
func (w *Workspace) follow(slug string, st mission.StageState, next mission.Next, out *Advanced) (*mission.StepEvent, error) {
	if next.Said != "" {
		out.Said = next.Said
	}
	var follows *mission.StepEvent
	for _, f := range next.Effects {
		e, err := w.effect(slug, st, f, out)
		if err != nil {
			return nil, err
		}
		if e != nil {
			follows = e
		}
	}
	x := next.Exit
	if x == nil {
		return follows, nil
	}
	m, err := w.Missions.Load(slug)
	if err != nil {
		return nil, wrap(err)
	}
	began := w.stepBegan(m, st.N)
	settle := func() {
		if x.Settled != "" {
			w.settleAsked(m, st.N, began, x.Settled)
		}
	}
	if x.Plain || x.By == AsWS.By() {
		said, err := w.tryPassStep(slug, st.N, x.By, x.Why, st.Step.Type)
		if err != nil {
			return nil, err
		}
		if said != "" {
			for _, f := range x.After {
				if _, err := w.effect(slug, st, f, out); err != nil {
					return nil, err
				}
			}
			settle()
			out.Said, out.Passed = said, true
		}
		return nil, nil
	}
	acc, err := w.acceptStage(slug, actorBy(x.By), x.Why)
	if err != nil {
		return nil, err
	}
	for _, f := range x.After {
		if _, err := w.effect(slug, st, f, out); err != nil {
			return nil, err
		}
	}
	settle()
	out.Accepted, out.Said, out.Passed = acc, acc.Next, true
	return nil, nil
}

// effect does one thing a kind asked for at step st. It gives back the
// event that came of it, where one did.
func (w *Workspace) effect(slug string, st mission.StageState, f mission.Effect, out *Advanced) (*mission.StepEvent, error) {
	switch f.Kind {
	case mission.EffectWatch:
		w.Missions.ReachWait(slug, st.N) //nolint:errcheck // since when: the step waits without it
	case mission.EffectAsk:
		if _, err := w.Missions.AskAtStep(slug, f.Verb, f.Text, st.N, f.Options...); err != nil {
			return nil, refused("not-asked", "could not ask the user: %v", err)
		}
	case mission.EffectLook:
		m, err := w.Missions.Load(slug)
		if err != nil {
			return nil, wrap(err)
		}
		// The step as it stands now: its watch says what's been heard.
		if cur, ok := currentStep(w.Missions, m); ok && cur.N == st.N {
			st = cur
		}
		results, _ := w.lookAtWait(m, st)
		out.Results = results
		return &mission.StepEvent{Kind: mission.StepLooked, Results: results, Text: lookSaid(results)}, nil
	case mission.EffectNote:
		w.waitNote(slug, st, actorBy(f.By), f.Text)
	case mission.EffectAnswered:
		m, err := w.Missions.Load(slug)
		if err != nil {
			return nil, wrap(err)
		}
		n := f.Task
		if t, open := m.StepTask(st.N); n == 0 && open {
			n = t.N
		}
		if n > 0 {
			if _, _, err := w.Missions.AnswerTask(slug, n, f.Text, f.By, f.Keep); err != nil {
				return nil, wrap(err)
			}
		}
	case mission.EffectActed:
		w.youActed(slug, actorBy(f.By))
	case mission.EffectDecide:
		// Kept first, so the answer is the log's latest, with what it
		// answers.
		if _, err := w.Missions.Decide(slug, mission.Decision{What: f.Text, By: f.By, Asked: f.Asked}); err != nil {
			return nil, wrap(err)
		}
	case mission.EffectWake:
		w.Notify(slug, mission.OrchestratorEvent{Trigger: f.Text})
	case mission.EffectSendBack:
		said, err := w.SendBack(slug, st.N, actorBy(f.By))
		if err != nil {
			return nil, err
		}
		out.Said = said
	case mission.EffectMoreTime:
		said, err := w.MoreTime(slug, st.N, 0, actorBy(f.By))
		if err != nil {
			return nil, err
		}
		out.Said = said
	case mission.EffectWrapUp:
		out.Said = w.wrapUp(slug, st.N, actorBy(f.By))
	case mission.EffectHold:
		m, err := w.Missions.Load(slug)
		if err != nil {
			return nil, wrap(err)
		}
		out.Said = w.holdStep(m, f.Text, st)
		if m, err = w.Missions.Load(slug); err != nil {
			return nil, wrap(err)
		}
		stand, who, until := w.stand(m, st)
		return &mission.StepEvent{Kind: mission.StepStood, Text: stand, By: who, Until: until}, nil
	case mission.EffectStartCrew:
		m, err := w.Missions.Load(slug)
		if err != nil {
			return nil, wrap(err)
		}
		out.Said = w.startStage(m, st)
		if m, err = w.Missions.Load(slug); err != nil {
			return nil, wrap(err)
		}
		stand, who, until := w.stand(m, st)
		return &mission.StepEvent{Kind: mission.StepStood, Text: stand, By: who, Until: until}, nil
	case mission.EffectOpenPR:
		m, err := w.Missions.Load(slug)
		if err != nil {
			return nil, wrap(err)
		}
		out.Said = w.openPRStep(m, st, f.Text)
		if m, err = w.Missions.Load(slug); err != nil {
			return nil, wrap(err)
		}
		stand, who, _ := w.stand(m, st)
		return &mission.StepEvent{Kind: mission.StepStood, Text: stand, By: who}, nil
	case mission.EffectUnask:
		logFailed(w.Missions.Ask(slug, "", "ws"))
	case mission.EffectAskPlanner:
		m, err := w.Missions.Load(slug)
		if err != nil {
			return nil, wrap(err)
		}
		c, err := w.askPlanner(m, f.Text, AsWS)
		if err != nil {
			return &mission.StepEvent{Kind: mission.StepPlannerFailed, Text: err.Error()}, nil
		}
		w.Missions.AppendLogAfter(slug, mission.Event{Kind: mission.EventNote, Crew: "ws", Text: fmt.Sprintf("asked the planner at step %d, in %s: write the steps after it", st.N, c.ID)})
		return &mission.StepEvent{Kind: mission.StepPlannerAsked, Text: c.ID}, nil
	}
	return nil, nil
}

// stepFailed says that something at step n couldn't be done, where
// nobody's there to be told: in the mission's log, for whoever reads it,
// and the workspace's. It gives back what it said; "" where the mission
// had only moved on from the step, which is no failure.
func (w *Workspace) stepFailed(slug string, n int, what string, err error) string {
	if err == nil || errors.Is(err, errStepMoved) {
		return ""
	}
	said := fmt.Sprintf("could not %s step %d: %v", what, n, err)
	execlog.Note(w.Root(), "step "+slug, "%s", said)
	w.Missions.AppendLogAfter(slug, mission.Event{Kind: mission.EventNote, Crew: "ws", Text: said})
	return said
}

// tell puts something that happened to the step the mission is at, if
// its kind is a machine, and nothing if it isn't, or the mission's moved
// on: for what's told from beside the step (the planner's turn beginning
// and ending, a capsule landing), which doesn't know what step it's at.
func (w *Workspace) tell(slug string, e mission.StepEvent, by Actor) Advanced {
	_, st, _, _, _, ok := w.machineStep(slug)
	if !ok {
		return Advanced{}
	}
	adv, err := w.advance(slug, st.N, e, by)
	w.stepFailed(slug, st.N, "tell ("+e.Kind+")", err)
	return adv
}

// passed passes step n by what happened at it (its checks met, its
// verifier's bundle showing them, every run of it done), for by, through
// its kind where that's a machine. It says what it did, or "" where the
// mission isn't at step n any more.
func (w *Workspace) passed(slug string, n int, by, why string, types ...string) (string, error) {
	if _, st, _, _, _, ok := w.machineStep(slug); ok && !st.Held() && st.N == n && slices.Contains(types, st.Step.Type) {
		adv, err := w.advance(slug, n, mission.StepEvent{Kind: mission.StepPassed, Text: why, By: by}, actorBy(by))
		if errors.Is(err, errStepMoved) {
			return "", nil
		}
		return adv.Said, err
	}
	return w.tryPassStep(slug, n, by, why, types...)
}

// answerAtStep answers a task of yours raised at a step of the plan the
// mission's at, by putting your answer to the step's kind: where it was
// raised is where it's answered. ok is false where the kind had nothing
// to say of it (an answer it didn't ask for, a step that waits for a call
// to start, a brief's stage), and it's answered as any other.
func (w *Workspace) answerAtStep(m *mission.Mission, t mission.Task, by Actor, text string) (Answered, bool, error) {
	out := Answered{Slug: m.Slug}
	_, st, _, _, _, ok := w.machineStep(m.Slug)
	if !ok || st.N != t.Step {
		// The step's moved on since it was asked. What marked a Wait done
		// is moot; anything else is answered as it would have been.
		_, done := mission.SaysDone(text)
		if t.Verb == mission.TaskDo && (done || strings.EqualFold(text, mission.ChecksPass)) {
			w.Missions.CloseTask(m.Slug, t.N, by.By(), "") //nolint:errcheck // moot either way
			out.Next = fmt.Sprintf("step %d already moved on", t.Step)
			return out, true, nil
		}
		return out, false, nil
	}
	if st.Held() {
		return out, false, nil
	}
	adv, err := w.advance(m.Slug, st.N, mission.StepEvent{Kind: mission.StepAnswered, Text: text, Task: &t}, by)
	if err != nil || !adv.Handled {
		return out, err != nil, err
	}
	out.Next = adv.Said
	return out, true, nil
}
