package mission

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// waitAt is a mission at step 2 of a plan, a Wait with the parameters
// given, and that step.
func waitAt(t *testing.T, params string) (*Mission, StageState) {
	t.Helper()
	plan, err := ParsePlan("## Z\n- Released.\n## Stops early\n- None.\n## Steps\n"+
		"1. Work: Build it.\n   - in: `api`\n2. Wait: **Release.** The release is tagged.\n"+params+
		"3. Work: Move on to it.\n   - in: `api`\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := &Mission{Slug: "s", Title: "T", Plan: plan}
	states, _ := m.StageProgress("")
	return m, states[1]
}

func effectKinds(fs []Effect) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Kind)
	}
	return out
}

const (
	waitOnYou      = "   - on: you\n"
	waitOnYouCheck = "   - on: you\n   - check: `test -f released` passes\n"
	waitWatched    = "   - on: the release workflow\n   - check: `test -f released` passes\n"
	waitNobody     = "   - on: the platform team\n"
)

// A Wait begins where who it's on and whether it's watched put it, and
// asks you only where it's yours.
func TestWaitKind_Enter(t *testing.T) {
	cases := []struct {
		name, params string
		phase        string
		yield        YieldKind
		who          string
		effects      []string
		asks, said   string
	}{
		{"on you", waitOnYou, WaitToDo, YieldDo, "", []string{EffectWatch, EffectAsk},
			"Step 1 is done. Step 2 is yours to do: Release. The release is tagged. Left: tag it. Mark done once it has happened", "step 2 waits for the user to mark done"},
		{"on you, watched", waitOnYouCheck, WaitToDo, YieldDo, "", []string{EffectWatch, EffectAsk},
			"Workspace watches (`test -f released`) and passes the step once it happens; or mark done to check now.", "step 2 waits for the user; Workspace watches"},
		{"on someone else, watched", waitWatched, WaitWatching, YieldOutside, "the release workflow", []string{EffectWatch},
			"", "step 2 waits on the release workflow: Workspace watches (`test -f released`)"},
		{"on someone else, nobody watching", waitNobody, WaitWaiting, YieldOutside, "the platform team", []string{EffectWatch},
			"", "step 2 waits on the platform team, unwatched: passes when marked done"},
	}
	for _, c := range cases {
		m, st := waitAt(t, c.params)
		next := waitKind{}.Enter(StepCtx{M: m, Step: st, Done: "Step 1 is done. ", Left: "Left: tag it."})
		if next.Phase == nil || next.Phase.Name != c.phase || next.Phase.Yield.Kind != c.yield || next.Phase.Yield.Who != c.who || next.Exit != nil {
			t.Errorf("%s: begins in %+v (exit %+v), want %s, %s %q", c.name, next.Phase, next.Exit, c.phase, c.yield, c.who)
		}
		if got := effectKinds(next.Effects); !slices.Equal(got, c.effects) {
			t.Errorf("%s: effects %v, want %v", c.name, got, c.effects)
		}
		if !strings.Contains(next.Said, c.said) {
			t.Errorf("%s: said %q, want it to say %q", c.name, next.Said, c.said)
		}
		if c.asks == "" {
			continue
		}
		ask := next.Effects[len(next.Effects)-1]
		if ask.Verb != TaskDo || !slices.Equal(ask.Options, []string{WaitDone}) || !strings.Contains(ask.Text, c.asks) {
			t.Errorf("%s: asks %+v, want it to say %q", c.name, ask, c.asks)
		}
	}
}

// What happens at a Wait, by the phase it's in: where it goes, what ws is
// to do, and whether it's passed, by whom and why.
func TestWaitKind_On(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	met := []CheckResult{{Check: "`test -f released` passes", Result: CheckMet}}
	unmet := []CheckResult{{Check: "`test -f released` passes", Result: CheckUnmet}}
	phase := func(name string, y Yield) StepPhase {
		return StepPhase{Name: name, Yield: y, Epoch: 1, Since: now.Add(-time.Hour)}
	}
	confirming := StepPhase{Name: WaitConfirming, Yield: busyYield(now.Add(confirmWithin)), Epoch: 2, Since: now, By: "you", Text: "Done: tagged v2"}

	cases := []struct {
		name, params string
		at           StepPhase
		e            StepEvent
		phase        string // the phase it goes to; "" stays
		yield        YieldKind
		effects      []string
		by, why      string // its exit; "" none
		settled      string
		after        []string
		said         string
	}{
		{name: "a look, met, passes it for ws", params: waitWatched, at: phase(WaitWatching, outsideYield("the release workflow")),
			e: StepEvent{Kind: StepLooked, Results: met}, by: "ws", why: "happened: `test -f released` is met", settled: "wait over"},
		{name: "a look, unmet, leaves it", params: waitWatched, at: phase(WaitWatching, outsideYield("the release workflow")),
			e: StepEvent{Kind: StepLooked, Results: unmet}},
		{name: "a look with nothing looked at leaves it", params: waitWatched, at: phase(WaitWatching, outsideYield("the release workflow")),
			e: StepEvent{Kind: StepLooked}},
		{name: "a look, met, passes one that's yours to do too", params: waitOnYouCheck, at: phase(WaitToDo, doYou),
			e: StepEvent{Kind: StepLooked, Results: met}, by: "ws", why: "happened: `test -f released` is met", settled: "wait over"},
		{name: "marked done, not watched, passes it with what you said", params: waitOnYou, at: phase(WaitToDo, doYou),
			e:       StepEvent{Kind: StepMarkedDone, By: "you", Text: "Done: tagged v2"},
			effects: []string{EffectAnswered, EffectNote}, by: "you", why: "marked done by the user: tagged v2", settled: "marked done"},
		{name: "marked done, watched, has ws look first", params: waitOnYouCheck, at: phase(WaitToDo, doYou),
			e:     StepEvent{Kind: StepMarkedDone, By: "you", Text: "Done: tagged v2"},
			phase: WaitConfirming, yield: YieldBusy, effects: []string{EffectLook}},
		{name: "that look, unmet, leaves it yours and asks again", params: waitOnYouCheck, at: confirming,
			e:     StepEvent{Kind: StepLooked, Results: unmet, Text: "`test -f released` passes (failed (exit 1))"},
			phase: WaitToDo, yield: YieldDo, effects: []string{EffectNote, EffectAsk, EffectActed},
			said: "checks not met yet (`test -f released` passes (failed (exit 1))): step 2 stays yours, still watching"},
		{name: "that look, met, passes it for you", params: waitOnYouCheck, at: confirming,
			e:       StepEvent{Kind: StepLooked, Results: met},
			effects: []string{EffectAnswered, EffectNote}, by: "you", why: "marked done by the user, and `test -f released` is met: tagged v2", settled: "marked done"},
		{name: "passed as is", params: waitOnYouCheck, at: phase(WaitToDo, doYou),
			e:       StepEvent{Kind: StepPassedAsIs, By: "you", Text: "Pass it"},
			effects: []string{EffectAnswered}, by: "you", why: "passed by the user, checks as they were", settled: "marked done"},
		{name: "accepted by you, with what you said kept once it's passed", params: waitNobody, at: phase(WaitWaiting, outsideYield("the platform team")),
			e:  StepEvent{Kind: StepAccepted, By: "you", Text: "deployed to prd at 14:02"},
			by: "you", why: "deployed to prd at 14:02", settled: "marked done", after: []string{EffectNote}},
		{name: "accepted by the orchestrator", params: waitNobody, at: phase(WaitWaiting, outsideYield("the platform team")),
			e:  StepEvent{Kind: StepAccepted, By: "orchestrator", Text: "the deploy's log shows it"},
			by: "orchestrator", why: "the deploy's log shows it", settled: "marked done"},
		{name: "time passing leaves a wait that's young", params: waitNobody, at: phase(WaitWaiting, outsideYield("the platform team")),
			e: StepEvent{Kind: StepTick, Now: now}},
		{name: "a wait nobody watches is yours to say of once it's waited a while", params: waitNobody,
			at:    StepPhase{Name: WaitWaiting, Yield: outsideYield("the platform team"), Epoch: 1, Since: now.Add(-StaleWait)},
			e:     StepEvent{Kind: StepTick, Now: now},
			phase: WaitHappened, yield: YieldAsk},
		{name: "or once all the mission's work has merged", params: waitNobody, at: phase(WaitWaiting, outsideYield("the platform team")),
			e:     StepEvent{Kind: StepTick, Now: now, Landed: true},
			phase: WaitHappened, yield: YieldAsk},
		{name: "a watched wait isn't, however long", params: waitWatched,
			at: StepPhase{Name: WaitWatching, Yield: outsideYield("the release workflow"), Epoch: 1, Since: now.Add(-3 * StaleWait)},
			e:  StepEvent{Kind: StepTick, Now: now, Landed: true}},
		{name: "a look that's still within its time is waited for", params: waitOnYouCheck, at: confirming,
			e: StepEvent{Kind: StepTick, Now: now.Add(time.Minute)}},
		{name: "a look that never came back is made again", params: waitOnYouCheck, at: confirming,
			e:     StepEvent{Kind: StepTick, Now: now.Add(confirmWithin + time.Second)},
			phase: WaitConfirming, yield: YieldBusy, effects: []string{EffectLook}},
	}
	for _, c := range cases {
		m, st := waitAt(t, c.params)
		next := waitKind{}.On(StepCtx{M: m, Step: st, Now: now}, c.at, c.e)
		switch {
		case c.phase == "" && next.Phase != nil:
			t.Errorf("%s: went to %+v, want it to stay", c.name, next.Phase)
		case c.phase != "" && (next.Phase == nil || next.Phase.Name != c.phase || next.Phase.Yield.Kind != c.yield):
			t.Errorf("%s: went to %+v, want %s (%s)", c.name, next.Phase, c.phase, c.yield)
		}
		if got := effectKinds(next.Effects); !slices.Equal(got, c.effects) {
			t.Errorf("%s: effects %v, want %v", c.name, got, c.effects)
		}
		switch x := next.Exit; {
		case c.by == "" && x != nil:
			t.Errorf("%s: passed (%+v), want it not to be", c.name, x)
		case c.by != "" && (x == nil || x.By != c.by || x.Why != c.why || x.Settled != c.settled || !slices.Equal(effectKinds(x.After), c.after)):
			t.Errorf("%s: exit %+v, want by %s, %q, settled %q, then %v", c.name, x, c.by, c.why, c.settled, c.after)
		}
		if c.said != "" && next.Said != c.said {
			t.Errorf("%s: said %q, want %q", c.name, next.Said, c.said)
		}
	}

	// The look ws makes for you carries what you said: who, and their words.
	m, st := waitAt(t, waitOnYouCheck)
	next := waitKind{}.On(StepCtx{M: m, Step: st, Now: now}, phase(WaitToDo, doYou), StepEvent{Kind: StepMarkedDone, By: "you", Text: "Done: tagged v2"})
	if p := next.Phase; p == nil || p.By != "you" || p.Text != "Done: tagged v2" || !p.Yield.Until.Equal(now.Add(confirmWithin)) {
		t.Errorf("confirming = %+v", p)
	}
}

// A step reached before phases were kept is in the phase its record and
// the mission's tasks show.
func TestWaitKind_Adopt(t *testing.T) {
	since := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, params string
		asked        bool
		phase        string
		yield        YieldKind
	}{
		{"on you", waitOnYou, true, WaitToDo, YieldDo},
		{"watched", waitWatched, false, WaitWatching, YieldOutside},
		{"nobody watching", waitNobody, false, WaitWaiting, YieldOutside},
		{"on someone else, and asked of you since", waitWatched, true, WaitToDo, YieldDo},
	} {
		m, st := waitAt(t, c.params)
		st.Record = &StageRecord{Watch: &Watch{Since: since}}
		if c.asked {
			m.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskDo, Step: 2, Text: "Tag it."}}
		}
		p := waitKind{}.Adopt(StepCtx{M: m, Step: st})
		if p.Name != c.phase || p.Yield.Kind != c.yield || !p.Since.Equal(since) || p.Epoch != 0 {
			t.Errorf("%s: adopted as %+v, want %s (%s) since it was reached", c.name, p, c.phase, c.yield)
		}
	}
}

func TestKindOf(t *testing.T) {
	_, st := waitAt(t, waitOnYou)
	if _, ok := KindOf(st.Step); !ok {
		t.Error("a Wait isn't a machine")
	}
	for _, typ := range []string{StepReview, StepDecide, StepLand} {
		if k, ok := KindOf(&Step{Type: typ}); !ok || k != (yoursKind{}) {
			t.Errorf("a %s step isn't a step of yours, as a machine", typ)
		}
	}
	for _, typ := range []string{StepWork, StepVerify} {
		if k, ok := KindOf(&Step{Type: typ}); !ok || k != (crewKind{}) {
			t.Errorf("a %s step isn't a step crew do, as a machine", typ)
		}
	}
	if k, ok := KindOf(&Step{Type: StepOpenPR}); !ok || k != (prKind{}) {
		t.Error("an Open Pull Request step isn't a machine")
	}
	if k, ok := KindOf(&Step{Type: StepPlan}); !ok || k != (planKind{}) {
		t.Error("a Plan step isn't a machine")
	}
	if _, ok := KindOf(nil); ok {
		t.Error("a brief's stage is a machine")
	}
}

// Your answer to a Wait's own question marks it done or passes it as it
// is; anything else, or an answer to something it didn't ask, isn't its
// to act on.
func TestWaitKind_Answered(t *testing.T) {
	m, st := waitAt(t, waitOnYou)
	c := StepCtx{M: m, Step: st}
	todo := StepPhase{Name: WaitToDo, Yield: doYou, Epoch: 1}
	task := &Task{N: 2, Kind: TaskYours, Verb: TaskDo, Step: 2}
	on := func(text string, task *Task) Next {
		return waitKind{}.On(c, todo, StepEvent{Kind: StepAnswered, By: "you", Text: text, Task: task})
	}
	if x := on("done: tagged v2", task).Exit; x == nil || x.Why != "marked done by the user: tagged v2" {
		t.Errorf("done: %+v", x)
	}
	if x := on("Pass it", task).Exit; x == nil || x.Why != "passed by the user, checks as they were" {
		t.Errorf("pass it: %+v", x)
	}
	if next := on("Who tags it?", task); !next.Unhandled() {
		t.Errorf("a question back: %+v", next)
	}
	if next := on("Done", &Task{N: 3, Verb: TaskApprove, Step: 2}); !next.Unhandled() {
		t.Errorf("done, to something it didn't ask: %+v", next)
	}
}

// A watched Wait whose check can't be looked at (its command won't run
// at all) isn't left watching for ever: it's yours, with why, asked
// once; and a look that later finds it met still passes it.
func TestWaitKind_ACheckThatCantBeLookedAt(t *testing.T) {
	m, st := yoursAt(t, "Wait: It's published.\n   - on: the release workflow\n   - check: `test -f published` passes")
	c := StepCtx{M: m, Step: st, Now: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	watching := waitKind{}.Enter(c).Phase
	if watching == nil || watching.Name != WaitWatching {
		t.Fatalf("begins in %+v", watching)
	}
	cant := []CheckResult{{Check: "`test -f published` passes", Result: CheckCantTell, Evidence: "no capsule to run in"}}
	next := waitKind{}.On(c, *watching, StepEvent{Kind: StepLooked, Results: cant})
	if next.Phase == nil || next.Phase.Name != WaitToDo || next.Phase.Yield.Kind != YieldDo || len(next.Effects) != 1 || next.Effects[0].Kind != EffectAsk ||
		!strings.Contains(next.Effects[0].Text, "ws can't look at what it watches for: `test -f published` passes (no capsule to run in)") {
		t.Fatalf("a look that can't tell: %+v, doing %+v", next.Phase, next.Effects)
	}
	if again := (waitKind{}).On(c, *next.Phase, StepEvent{Kind: StepLooked, Results: cant}); !again.Unhandled() {
		t.Errorf("looked at again, yours already: %+v", again)
	}
	unmet := []CheckResult{{Check: "`test -f published` passes", Result: CheckUnmet, Evidence: "exit 1"}}
	if not := (waitKind{}).On(c, *watching, StepEvent{Kind: StepLooked, Results: unmet}); !not.Unhandled() {
		t.Errorf("not yet, while watching: %+v", not)
	}
	met := []CheckResult{{Check: "`test -f published` passes", Result: CheckMet}}
	if passed := (waitKind{}).On(c, *next.Phase, StepEvent{Kind: StepLooked, Results: met}); passed.Exit == nil || passed.Exit.By != "ws" {
		t.Errorf("met, once yours: %+v", passed)
	}
}

// A look you ask for is ws's while it looks: the step's looking, and
// reads so, in place of yours to do or watching. Not there yet, it's
// where it rested; met, it's passed.
func TestWaitKind_ALookYouAskFor(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m, st := yoursAt(t, "Wait: It's tagged.\n   - on: you\n   - check: `test -f tagged` passes")
	c := StepCtx{M: m, Step: st, Now: now}
	rest := waitKind{}.Adopt(c)
	asked := waitKind{}.On(c, rest, StepEvent{Kind: StepLookAsked, By: "you"})
	if p := asked.Phase; p == nil || p.Name != WaitLooking || p.Yield.Kind != YieldBusy || !p.Yield.Until.Equal(now.Add(confirmWithin)) {
		t.Fatalf("asked to look: %+v", asked.Phase)
	}
	looking := *asked.Phase
	unmet := []CheckResult{{Check: "`test -f tagged` passes", Result: CheckUnmet, Evidence: "exit 1"}}
	for _, e := range []StepEvent{{Kind: StepLooked, Results: unmet}, {Kind: StepRestarted}, {Kind: StepTick, Now: now.Add(confirmWithin + time.Second)}} {
		if next := (waitKind{}).On(c, looking, e); next.Phase == nil || next.Phase.Name != rest.Name || next.Phase.Yield.Kind != rest.Yield.Kind {
			t.Errorf("%s while looking: %+v, want %s", e.Kind, next.Phase, rest.Name)
		}
	}
	met := []CheckResult{{Check: "`test -f tagged` passes", Result: CheckMet}}
	if next := (waitKind{}).On(c, looking, StepEvent{Kind: StepLooked, Results: met}); next.Exit == nil || next.Exit.By != "ws" {
		t.Errorf("met while looking: %+v", next)
	}
	if next := (waitKind{}).On(c, looking, StepEvent{Kind: StepLookAsked, By: "you"}); !next.Unhandled() {
		t.Errorf("asked again while looking: %+v", next)
	}

	// It reads as ws's while it looks, though the step's yours to do.
	started := now.Add(-time.Hour)
	recordFor(m, m.Plan.Stages(), m.Plan.Stages()[0]).Accepted = &started
	r := recordFor(m, m.Plan.Stages(), st.Stage)
	looking.Epoch, looking.Since = 2, now
	r.Started, r.Phase = &started, &looking
	m.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskDo, Step: 2, Text: "Step 2 is yours to do: tag it.", By: "ws", At: started}}
	s := Snapshot{M: m, State: Active, Now: now}
	hs := Resolve(s)
	if hs[0].Court != CourtAgent || !strings.Contains(hs[0].Text, "ws is looking at what step 2 waits for") || slices.ContainsFunc(hs, func(h Headline) bool { return h.Court == CourtYou }) {
		t.Errorf("while looking it reads %q (%s), with %v", hs[0].Text, hs[0].Court, kindStrings(kindsOf(hs)))
	}
	if mc := MachineOf(s); len(mc.Problems) != 0 {
		t.Errorf("while looking: %+v", mc.Problems)
	}
	s.Now = now.Add(confirmWithin + time.Minute)
	if h := Resolve(s)[0]; h.Court != CourtYou {
		t.Errorf("past its time it reads %q (%s)", h.Text, h.Court)
	}
}
