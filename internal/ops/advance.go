package ops

import (
	"errors"
	"fmt"
	"slices"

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
// So far Wait is the one kind that's a machine (mission.KindOf): every
// other is reached and passed as before (reachStep).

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
}

// errStepMoved is an event for a step the mission isn't at any more, or
// whose kind isn't a machine.
var errStepMoved = errors.New("the mission isn't at that step")

// machineStep is the step the mission is at, with its kind and the phase
// it's in, when its kind is a machine and it's been reached (it isn't
// waiting for someone's call to start). kept is the epoch of the phase
// its record keeps: 0 for a step reached before phases were kept, whose
// phase is as its kind adopts it.
func (w *Workspace) machineStep(slug string) (m *mission.Mission, st mission.StageState, kind mission.StepKind, p mission.StepPhase, kept int, ok bool) {
	m, err := w.Missions.Load(slug)
	if err != nil {
		return nil, st, nil, p, 0, false
	}
	st, at := currentStep(w.Missions, m)
	if !at || st.Held() {
		return m, st, nil, p, 0, false
	}
	kind, is := mission.KindOf(st.Step)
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
	if st.Step.Type == mission.StepOpenPR {
		c.Stand, c.StandWho = w.prStand(m, st)
	}
	return c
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
// for a kind whose phase follows what ws does at it (an Open Pull Request
// step): after ws has opened its pull request, read what GitHub says of
// it, or marked it ready.
func (w *Workspace) stood(slug string) {
	m, st, _, _, _, ok := w.machineStep(slug)
	if !ok || st.Step.Type != mission.StepOpenPR {
		return
	}
	stand, who := w.prStand(m, st)
	w.advance(slug, st.N, mission.StepEvent{Kind: mission.StepStood, Text: stand, By: who}, AsWS) //nolint:errcheck // moved on meanwhile: nothing to say
}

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
	kind, ok := mission.KindOf(st.Step)
	if !ok {
		return ""
	}
	kept := 0
	if p := st.Phase(); p != nil {
		kept = p.Epoch // reached again (you going on at it): it begins again
	}
	next := kind.Enter(w.enterCtx(m, done, st))
	var out Advanced
	follows, err := w.follow(m.Slug, st, kept, next, AsWS, &out)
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

// advance puts an event at step n to its kind, for by, and follows what
// comes of it. errStepMoved where the mission isn't at step n (it's been
// passed meanwhile), or its kind isn't a machine; an event made for a
// phase the step has since left (Epoch) is dropped, and comes to nothing.
func (w *Workspace) advance(slug string, n int, e mission.StepEvent, by Actor) (Advanced, error) {
	var out Advanced
	// An event's effects may come to another (a look's results), a few
	// deep at most.
	for range 4 {
		m, st, kind, p, kept, ok := w.machineStep(slug)
		if !ok || st.N != n {
			return out, errStepMoved
		}
		if e.Epoch != 0 && e.Epoch != kept {
			return out, nil
		}
		if e.By == "" {
			e.By = by.By()
		}
		if e.Now.IsZero() {
			e.Now = w.now()
		}
		next := kind.On(w.stepCtx(m, st), p, e)
		if kept == 0 && next.Phase == nil && next.Exit == nil {
			// Reached before phases were kept, and staying where its kind
			// adopted it: that's kept from now.
			next.Phase = &p
		}
		follows, err := w.follow(slug, st, kept, next, by, &out)
		if err != nil || follows == nil {
			return out, err
		}
		e = *follows
	}
	return out, nil
}

// follow does what a kind said follows: keeps the step's phase, does each
// thing asked for, and passes the step where it's leaving. It gives back
// the event that came of what it did, if one did.
func (w *Workspace) follow(slug string, st mission.StageState, kept int, next mission.Next, by Actor, out *Advanced) (*mission.StepEvent, error) {
	if next.Said != "" {
		out.Said = next.Said
	}
	if next.Phase != nil {
		if _, err := w.Missions.SetPhase(slug, st.N, kept, *next.Phase); err != nil {
			if errors.Is(err, mission.ErrStageMoved) {
				return nil, nil // moved on, or moved by someone else, meanwhile
			}
			return nil, wrap(err)
		}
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
		if said := w.passStep(slug, st.N, x.By, x.Why, st.Step.Type); said != "" {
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
	case mission.EffectOpenPR:
		m, err := w.Missions.Load(slug)
		if err != nil {
			return nil, wrap(err)
		}
		out.Said = w.openPRStep(m, st, f.Text)
		if m, err = w.Missions.Load(slug); err != nil {
			return nil, wrap(err)
		}
		stand, who := w.prStand(m, st)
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

// tell puts something that happened to the step the mission is at, if
// its kind is a machine, and nothing if it isn't, or the mission's moved
// on: for what's told from beside the step (the planner's turn beginning
// and ending, a capsule landing), which doesn't know what step it's at.
func (w *Workspace) tell(slug string, e mission.StepEvent, by Actor) Advanced {
	_, st, _, _, _, ok := w.machineStep(slug)
	if !ok {
		return Advanced{}
	}
	adv, _ := w.advance(slug, st.N, e, by) // moved on meanwhile: nothing to tell
	return adv
}
