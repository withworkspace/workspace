package mission

import (
	"slices"
	"strings"
	"testing"
	"time"
)

var crewNow = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

// crewAt is a mission at step 2, a Work step with a check, c1 on it.
func crewAt(t *testing.T, edit func(m *Mission)) StepCtx {
	t.Helper()
	m, st := yoursAt(t, "Work: Fix it.\n   - in: `api`\n   - check: `go test ./...` passes")
	m.Crew = []Crew{{ID: "c1", Capsule: "api/fix", Started: crewNow.Add(-time.Hour)}}
	if edit != nil {
		edit(m)
	}
	return StepCtx{M: m, Step: st, Now: crewNow}
}

func ended(m *Mission) {
	at := crewNow.Add(-time.Minute)
	m.Crew[0].Ended = &at
}

func round(results ...string) CheckRound {
	r := CheckRound{Crew: "c1", Capsule: "api/fix", Commit: "abc", N: 1}
	for i, res := range results {
		r.Results = append(r.Results, CheckResult{Check: []string{"`go test ./...` passes", "the cause is named"}[i], Result: res})
	}
	return r
}

func working() StepPhase  { return crewPhase(CrewStepWorking, "c1", time.Time{}) }
func checking() StepPhase { return crewPhase(CrewStepChecking, "", crewNow.Add(crewCheckWithin)) }

// A step crew do begins by starting them, and is where that leaves it.
func TestCrewKind_Starting(t *testing.T) {
	c := crewAt(t, nil)
	next := crewKind{}.Enter(c)
	if p := next.Phase; p == nil || p.Name != CrewStepStarting || p.Yield.Kind != YieldBusy || !p.Yield.Until.Equal(crewNow.Add(crewStartWithin)) ||
		!slices.Equal(effectKinds(next.Effects), []string{EffectStartCrew}) {
		t.Fatalf("begins in %+v, doing %+v", next.Phase, next.Effects)
	}
	starting := *next.Phase
	for _, tc := range []struct {
		outcome, who string
		phase        string
		yield        YieldKind
		asks         string
	}{
		{StartLaunched, "c2", CrewStepWorking, YieldAgent, ""},
		{StartQueued, "", CrewStepQueued, YieldAsk, ""},
		{StartAsked, "", CrewStepYours, YieldAsk, ""},
		{StartFailed, "", CrewStepYours, YieldAsk, "Step 2 wasn't started: step 2 names no capsule of the mission, so not started. Put that right, then go on to start it."},
	} {
		next := crewKind{}.On(c, starting, StepEvent{Kind: StepStarted, Text: tc.outcome, Who: tc.who, Said: "step 2 names no capsule of the mission, so not started."})
		if p := next.Phase; p == nil || p.Name != tc.phase || p.Yield.Kind != tc.yield || p.Yield.Who != tc.who && tc.who != "" {
			t.Errorf("%s: went to %+v, want %s (%s)", tc.outcome, p, tc.phase, tc.yield)
		}
		if tc.asks == "" != (len(next.Effects) == 0) {
			t.Errorf("%s: effects %+v", tc.outcome, next.Effects)
		} else if tc.asks != "" && (next.Effects[0].Kind != EffectAsk || next.Effects[0].Verb != TaskApprove || next.Effects[0].Text != tc.asks) {
			t.Errorf("%s: asks %+v", tc.outcome, next.Effects[0])
		}
	}
	// What moves around it while ws is starting its crew isn't what it
	// waits on.
	if next := (crewKind{}).On(c, starting, StepEvent{Kind: StepMoved}); !next.Unhandled() {
		t.Errorf("moved while starting: %+v", next)
	}
	// Starting that never came back gives way to where the step rests.
	if next := (crewKind{}).On(c, starting, StepEvent{Kind: StepTick, Now: crewNow.Add(time.Minute)}); !next.Unhandled() {
		t.Errorf("starting, within its time: %+v", next)
	}
	gone := crewAt(t, ended)
	if next := (crewKind{}).On(gone, starting, StepEvent{Kind: StepTick, Now: crewNow.Add(crewStartWithin + time.Second)}); next.Phase == nil || next.Phase.Name != CrewStepIdle {
		t.Errorf("starting, past its time, nobody up: %+v", next.Phase)
	}
}

// Where a step crew do rests is where the mission's record puts it.
func TestCrewKind_Rests(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(m *Mission)
		phase string
		yield YieldKind
		who   string
	}{
		{"crew on it", nil, CrewStepWorking, YieldAgent, "c1"},
		{"crew on it, whatever's asked", func(m *Mission) {
			m.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskChecks, Step: 2}}
		}, CrewStepWorking, YieldAgent, "c1"},
		{"its crew handed back, and asked of you at it", func(m *Mission) {
			m.Crew[0].Status = CrewDone
			m.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskChecks, Step: 2}}
		}, CrewStepYours, YieldAsk, ""},
		{"crew queued", func(m *Mission) { ended(m); m.Dispatch = &Dispatch{Text: "Fix it.", Stage: 2} }, CrewStepQueued, YieldAsk, ""},
		{"a question beside it", func(m *Mission) {
			ended(m)
			m.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskAnswer, Text: "Retry?", By: "orchestrator"}}
		}, CrewStepAsked, YieldAsk, ""},
		{"a wait outside", func(m *Mission) { ended(m); m.Waiting = &Proposal{Text: "the platform team"} }, CrewStepWaiting, YieldOutside, "the platform team"},
		{"nobody, and nothing asked", ended, CrewStepIdle, YieldAsk, ""},
		{"only a briefing agent", func(m *Mission) { m.Crew[0].Role = RoleBriefing }, CrewStepIdle, YieldAsk, ""},
	} {
		c := crewAt(t, tc.edit)
		if p := crewRests(c); p.Name != tc.phase || p.Yield.Kind != tc.yield || p.Yield.Who != tc.who {
			t.Errorf("%s: rests in %+v, want %s (%s %q)", tc.name, p, tc.phase, tc.yield, tc.who)
		}
		// Said to have moved, it's there; said again, it stays.
		idle := crewPhase(CrewStepIdle, "", time.Time{})
		next := crewKind{}.On(c, idle, StepEvent{Kind: StepMoved})
		if tc.phase == CrewStepIdle {
			if next.Phase != nil {
				t.Errorf("%s: moved from idle to %+v", tc.name, next.Phase)
			}
			continue
		}
		if next.Phase == nil || next.Phase.Name != tc.phase {
			t.Errorf("%s: moved to %+v", tc.name, next.Phase)
		} else if again := (crewKind{}).On(c, *next.Phase, StepEvent{Kind: StepMoved}); again.Phase != nil {
			t.Errorf("%s: moved again to %+v", tc.name, again.Phase)
		}
	}
}

// Crew reporting done, their turn or their session ending, and the
// orchestrator looking.
func TestCrewKind_CrewAndOrchestrator(t *testing.T) {
	deciding := crewPhase(CrewStepDeciding, "", crewNow.Add(time.Minute))
	settling := crewPhase(CrewStepSettling, "c1", time.Time{})
	cases := []struct {
		name    string
		edit    func(m *Mission)
		at      StepPhase
		e       StepEvent
		phase   string // "" stays
		effects []string
		wakes   string // the trigger it wakes the orchestrator with
	}{
		{name: "done, with checks to run", at: working(), e: StepEvent{Kind: StepCrewDone, Who: "c1", Unchecked: true},
			phase: CrewStepChecking, effects: []string{EffectRunChecks}},
		{name: "done, nothing to check: the orchestrator's", at: working(), e: StepEvent{Kind: StepCrewDone, Who: "c1"},
			effects: []string{EffectWake}, wakes: "done"},
		{name: "done again while it's checked", at: checking(), e: StepEvent{Kind: StepCrewDone, Who: "c1"}},
		{name: "their turn ends: the orchestrator's, where it's its", at: working(), e: StepEvent{Kind: StepTurnEnded, Who: "c1"},
			effects: []string{EffectWake}, wakes: "quiet"},
		{name: "their turn ends, the step waiting on it", at: settling, e: StepEvent{Kind: StepTurnEnded, Who: "c1", Settles: true},
			effects: []string{EffectRecheck}},
		{name: "their session ends: the orchestrator's", edit: ended, at: working(), e: StepEvent{Kind: StepCrewEnded, Who: "c1"},
			effects: []string{EffectWake}, wakes: "ended"},
		{name: "their session ends, the step waiting on their turn", edit: ended, at: settling, e: StepEvent{Kind: StepCrewEnded, Who: "c1"},
			effects: []string{EffectRecheck}},
		{name: "stopped by someone: where it rests", edit: ended, at: working(), e: StepEvent{Kind: StepCrewEnded, Who: "c1", Stopped: true},
			phase: CrewStepIdle},
		{name: "stopped while ws checks: it's the check it waits on", edit: ended, at: checking(), e: StepEvent{Kind: StepCrewEnded, Who: "c1", Stopped: true}},
		{name: "the orchestrator looks, nobody on the step", edit: ended, at: crewPhase(CrewStepIdle, "", time.Time{}),
			e: StepEvent{Kind: StepWoke, Text: "ended", Taken: true, Until: crewNow.Add(time.Minute)}, phase: CrewStepDeciding},
		{name: "the orchestrator looks, crew on the step", at: working(),
			e: StepEvent{Kind: StepWoke, Text: "answer", Taken: true, Until: crewNow.Add(time.Minute)}},
		{name: "the orchestrator looks, ws mid-check", edit: ended, at: checking(),
			e: StepEvent{Kind: StepWoke, Text: "answer", Taken: true, Until: crewNow.Add(time.Minute)}},
		{name: "nobody took it: where it rests", edit: ended, at: working(), e: StepEvent{Kind: StepWoke, Text: "ended"}, phase: CrewStepIdle},
		{name: "its run's over: where it rests", edit: ended, at: deciding, e: StepEvent{Kind: StepOrchestrated}, phase: CrewStepIdle},
		{name: "its run's over, having sent it back", at: deciding, e: StepEvent{Kind: StepOrchestrated}, phase: CrewStepWorking},
		{name: "its run's over, beside crew at work", at: working(), e: StepEvent{Kind: StepOrchestrated}},
		{name: "its run past the time it had", edit: ended, at: deciding, e: StepEvent{Kind: StepTick, Now: crewNow.Add(2 * time.Minute)}, phase: CrewStepIdle},
		{name: "its run within its time", edit: ended, at: deciding, e: StepEvent{Kind: StepTick, Now: crewNow}},
		{name: "what moves around it while the orchestrator's looking", at: deciding, e: StepEvent{Kind: StepMoved}},
	}
	for _, tc := range cases {
		next := crewKind{}.On(crewAt(t, tc.edit), tc.at, tc.e)
		switch {
		case tc.phase == "" && next.Phase != nil:
			t.Errorf("%s: went to %+v, want it to stay", tc.name, next.Phase)
		case tc.phase != "" && (next.Phase == nil || next.Phase.Name != tc.phase):
			t.Errorf("%s: went to %+v, want %s", tc.name, next.Phase, tc.phase)
		}
		if got := effectKinds(next.Effects); !slices.Equal(got, tc.effects) {
			t.Errorf("%s: effects %v, want %v", tc.name, got, tc.effects)
		}
		if tc.wakes != "" && (next.Effects[0].Text != tc.wakes || next.Effects[0].Who != "c1") {
			t.Errorf("%s: wakes with %+v", tc.name, next.Effects[0])
		}
		if next.Exit != nil {
			t.Errorf("%s: passed (%+v)", tc.name, next.Exit)
		}
	}
	// The orchestrator's run begun, until when it counts is kept.
	late := crewNow.Add(10 * time.Minute)
	if next := (crewKind{}).On(crewAt(t, ended), deciding, StepEvent{Kind: StepWoke, Taken: true, Until: late}); next.Phase == nil || !next.Phase.Yield.Until.Equal(late) {
		t.Errorf("its run begun: %+v", next.Phase)
	}
}

// What follows a round of a Work step's checks.
func TestCrewKind_Checked(t *testing.T) {
	base := Checked{MaxRounds: 3, MaxKey: "missions.max_rounds", Running: true, Shown: "P", Cant: "check 2"}
	with := func(r CheckRound, edit func(f *Checked)) *Checked {
		f := base
		f.Round = r
		if edit != nil {
			edit(&f)
		}
		return &f
	}
	metRound, unmet, cant := round(CheckMet, CheckMet), round(CheckMet, CheckUnmet), round(CheckMet, CheckCantTell)
	cases := []struct {
		name    string
		f       *Checked
		phase   string // "" stays
		effects []string
		by, why string // its exit
		said    string
		asks    string // in what it asks you
	}{
		{name: "all met: passed, for ws", f: with(metRound, nil), phase: CrewStepPassing,
			by: "ws", why: "checks met (round 1)", said: "step 2's checks met"},
		{name: "all met, a review of yours open", f: with(metRound, func(f *Checked) { f.Blocked = "changes asked on api/fix" }), phase: CrewStepYours,
			said: "step 2's checks met, and it passes once the user's review is settled: changes asked on api/fix"},
		{name: "all met, and done reported again since", f: with(metRound, func(f *Checked) { f.DoneAgain = "c1" }),
			said: "step 2's checks met, and c1 has reported done again since: ws checks that"},
		{name: "all met, its crew in a turn since", f: with(metRound, func(f *Checked) { f.InTurn = true }), phase: CrewStepSettling,
			effects: []string{EffectLog}, said: "step 2's checks met (round 1): passes when c1's current turn ends"},
		{name: "all met, the work changed, its crew there", f: with(metRound, func(f *Checked) { f.Moved = "api/fix now at def, checks ran at abc" }),
			effects: []string{EffectTellCrew}},
		{name: "all met, the work changed, its crew gone", f: with(metRound, func(f *Checked) { f.Moved, f.Running = "api/fix now at def, checks ran at abc", false }),
			phase: CrewStepYours, effects: []string{EffectAsk},
			said: "step 2's checks aren't all met (2 of 2 met): it's the user's, as the work changed since checks ran (api/fix now at def, checks ran at abc)",
			asks: "The work changed since checks ran (api/fix now at def, checks ran at abc). Pass as is, send back to c1 with what's unmet, or say what to do."},
		{name: "one run of several, met", f: with(metRound, func(f *Checked) { f.Instance = true }), effects: []string{EffectInstanceDone}},
		{name: "nobody could tell", f: with(cant, nil), phase: CrewStepYours, effects: []string{EffectAsk},
			asks: "The judge could not decide on check 2: your call. Pass as is"},
		{name: "unmet: a step up is tried first", f: with(unmet, nil), effects: []string{EffectStepUp}},
		{name: "unmet, the most rounds allowed", f: with(func() CheckRound { r := unmet; r.N = 3; return r }(), nil), phase: CrewStepYours, effects: []string{EffectAsk},
			asks: "3 rounds unmet, the most allowed (missions.max_rounds). Pass as is"},
		{name: "unmet, and you've approved what shows them", f: with(cant, func(f *Checked) { f.Approved = []string{"b1"} }), phase: CrewStepPassing,
			by: "you", why: "you approved b1 (round 1: 1 of 2 met; can't tell: the cause is named)"},
	}
	for _, tc := range cases {
		next := crewKind{}.On(crewAt(t, nil), checking(), StepEvent{Kind: StepChecked, Checked: tc.f})
		switch {
		case tc.phase == "" && next.Phase != nil:
			t.Errorf("%s: went to %+v, want it to stay", tc.name, next.Phase)
		case tc.phase != "" && (next.Phase == nil || next.Phase.Name != tc.phase):
			t.Errorf("%s: went to %+v, want %s", tc.name, next.Phase, tc.phase)
		}
		if got := effectKinds(next.Effects); !slices.Equal(got, tc.effects) {
			t.Errorf("%s: effects %v, want %v", tc.name, got, tc.effects)
		}
		switch x := next.Exit; {
		case tc.by == "" && x != nil:
			t.Errorf("%s: passed (%+v)", tc.name, x)
		case tc.by != "" && (x == nil || x.By != tc.by || x.Why != tc.why || !x.Plain || x.OrElse == nil):
			t.Errorf("%s: exit %+v, want by %s, %q, and its kind told if that fails", tc.name, x, tc.by, tc.why)
		}
		if tc.said != "" && next.Said != tc.said {
			t.Errorf("%s: said %q, want %q", tc.name, next.Said, tc.said)
		}
		if tc.asks != "" {
			ask := next.Effects[len(next.Effects)-1]
			if ask.Verb != TaskChecks || !slices.Equal(ask.Options, []string{ChecksPass, ChecksSendBack}) || !strings.Contains(ask.Text, tc.asks) {
				t.Errorf("%s: asks %+v, want it to say %q", tc.name, ask, tc.asks)
			}
		}
	}
}

// What follows what ws did after a round: a step up tried, its crew told,
// the orchestrator woken, a pass that failed.
func TestCrewKind_AfterChecked(t *testing.T) {
	f := &Checked{Round: round(CheckMet, CheckUnmet), MaxRounds: 3, MaxKey: "missions.max_rounds", Running: true, Shown: "P",
		Moved: "api/fix now at def, checks ran at abc"}
	c := crewAt(t, nil)

	// A step up: started, it's where that leaves it; not, the
	// orchestrator's, and with it not there, yours.
	up := crewKind{}.On(c, checking(), StepEvent{Kind: StepUpTried, OK: true, Said: "started c2 a level up", Checked: f})
	if up.Phase == nil || up.Phase.Name != CrewStepWorking || up.Said != "started c2 a level up" {
		t.Errorf("stepped up: %+v", up)
	}
	not := crewKind{}.On(c, checking(), StepEvent{Kind: StepUpTried, Checked: f})
	if not.Phase == nil || not.Phase.Name != CrewStepDeciding || !slices.Equal(effectKinds(not.Effects), []string{EffectWake}) || not.Effects[0].Text != "checks" ||
		not.Said != "step 2's checks aren't all met (1 of 2 met; unmet: the cause is named): the orchestrator decides what follows, by the process" {
		t.Errorf("no step up: %+v", not)
	}
	deciding := *not.Phase
	off := crewKind{}.On(c, deciding, StepEvent{Kind: StepWoke, Text: "checks", Checked: f})
	if off.Phase == nil || off.Phase.Name != CrewStepYours || !slices.Equal(effectKinds(off.Effects), []string{EffectAsk}) ||
		!strings.Contains(off.Effects[0].Text, "The orchestrator is not running to send back.") {
		t.Errorf("the orchestrator not there: %+v", off)
	}

	// Its crew told to report again: back with them; or they couldn't be
	// reached, and it's yours.
	told := crewKind{}.On(c, checking(), StepEvent{Kind: StepToldCrew, OK: true, Checked: f})
	if told.Phase == nil || told.Phase.Name != CrewStepWorking || !slices.Equal(effectKinds(told.Effects), []string{EffectLog}) ||
		told.Said != "step 2's checks met (round 1), but the work changed since (api/fix now at def, checks ran at abc): asked c1 to report done again" {
		t.Errorf("told: %+v", told)
	}
	if unreached := (crewKind{}).On(c, checking(), StepEvent{Kind: StepToldCrew, Checked: f}); unreached.Phase == nil || unreached.Phase.Name != CrewStepYours {
		t.Errorf("couldn't be told: %+v", unreached)
	}

	// A pass that failed: yours, with why, asked once.
	passing := crewPhase(CrewStepPassing, "", crewNow.Add(time.Minute))
	failed := crewKind{}.On(c, passing, StepEvent{Kind: StepPassFailed, Text: "a review asks for changes", Checked: f})
	if failed.Phase == nil || failed.Phase.Name != CrewStepYours || !strings.Contains(failed.Effects[0].Text, "Could not pass the step: a review asks for changes.") {
		t.Errorf("a pass that failed: %+v", failed)
	}
	asked := *f
	asked.Asked = true
	again := crewKind{}.On(c, passing, StepEvent{Kind: StepPassFailed, Text: "a review asks for changes", Checked: &asked})
	if len(again.Effects) != 0 || again.Said != "step 2's checks met, and ws still couldn't pass it: a review asks for changes" {
		t.Errorf("a pass that failed, asked already: %+v", again)
	}
	// Tried on your approval: asked with what it was about to ask.
	approved := passing
	approved.Text = "the judge could not decide on check 2: your call"
	if next := (crewKind{}).On(c, approved, StepEvent{Kind: StepPassFailed, Text: "x", Checked: f}); next.Exit != nil || !strings.Contains(next.Effects[0].Text, "The judge could not decide on check 2: your call.") {
		t.Errorf("a pass on your approval that failed: %+v", next)
	}
}

// What follows a round of a Verify step.
func TestCrewKind_Verified(t *testing.T) {
	m, st := yoursAt(t, "Verify: It works in the browser.\n   - in: `api`\n   - check: the page loads")
	c := StepCtx{M: m, Step: st, Now: crewNow}
	base := Checked{MaxRounds: 3, MaxKey: "missions.max_rounds", Bundle: "b2", Worker: "c1"}
	with := func(r CheckRound, edit func(f *Checked)) *Checked {
		f := base
		f.Round = r
		f.Round.Crew = "c2"
		if edit != nil {
			edit(&f)
		}
		return &f
	}
	metRound, unmet := round(CheckMet), round(CheckUnmet)

	next := crewKind{}.On(c, checking(), StepEvent{Kind: StepChecked, Checked: with(metRound, nil)})
	if x := next.Exit; x == nil || x.By != "ws" || x.Why != "verified by b2 (1 of 1 met)" || !x.Plain || next.Said != "step 2 is verified: 1 of 1 met" {
		t.Errorf("verified: %+v, said %q", next.Exit, next.Said)
	}
	next = crewKind{}.On(c, checking(), StepEvent{Kind: StepChecked, Checked: with(metRound, func(f *Checked) { f.Blocked = "changes asked" })})
	if next.Exit != nil || next.Said != "step 2 is verified, and passes once the user's review is settled: changes asked" {
		t.Errorf("verified, a review open: %+v", next)
	}
	next = crewKind{}.On(c, checking(), StepEvent{Kind: StepChecked, Checked: with(unmet, nil)})
	if !slices.Equal(effectKinds(next.Effects), []string{EffectSendBackWork}) || next.Effects[0].Who != "c1" {
		t.Errorf("unmet: %+v", next)
	}
	next = crewKind{}.On(c, checking(), StepEvent{Kind: StepChecked, Checked: with(unmet, func(f *Checked) { f.Worker = "" })})
	if next.Phase == nil || next.Phase.Name != CrewStepYours || !strings.Contains(next.Effects[0].Text, "Step 2 verification, round 1 (b2): 0 of 1 met") ||
		!strings.Contains(next.Effects[0].Text, "No crew in api/fix to send the work back to.") {
		t.Errorf("unmet, nobody to send it to: %+v", next)
	}
	next = crewKind{}.On(c, checking(), StepEvent{Kind: StepChecked, Checked: with(func() CheckRound { r := unmet; r.N = 3; return r }(), nil)})
	if next.Phase == nil || next.Phase.Name != CrewStepYours || next.Said != "step 2 isn't verified (0 of 1 met; unmet: `go test ./...` passes): it's the user's, as 3 rounds unmet, the most allowed (missions.max_rounds)" {
		t.Errorf("unmet, the most rounds: %+v", next)
	}
	// Sent back: with the crew who made it; or it couldn't be.
	f := with(unmet, nil)
	sent := crewKind{}.On(c, checking(), StepEvent{Kind: StepSentBack, OK: true, Said: "told c1 to carry on at step 1", Checked: f})
	if sent.Phase == nil || sent.Phase.Name != CrewStepWorking || sent.Phase.Yield.Who != "c1" ||
		sent.Said != "step 2 isn't verified (0 of 1 met; unmet: `go test ./...` passes): told c1 to carry on at step 1" {
		t.Errorf("sent back: %+v", sent)
	}
	if not := (crewKind{}).On(c, checking(), StepEvent{Kind: StepSentBack, Text: "c1 can't be reached", Checked: f}); not.Phase == nil || not.Phase.Name != CrewStepYours ||
		!strings.Contains(not.Effects[0].Text, "Could not send the work back to c1 (c1 can't be reached).") {
		t.Errorf("couldn't be sent back: %+v", not)
	}
}

// Passed by what happened, or by someone's call; and your answers to
// what ws asked of it.
func TestCrewKind_PassedAndAnswered(t *testing.T) {
	c := crewAt(t, nil)
	if x := (crewKind{}).On(c, working(), StepEvent{Kind: StepPassed, By: "ws", Text: "checks met, in every repo"}).Exit; x == nil || x.By != "ws" || !x.Plain {
		t.Errorf("passed: %+v", x)
	}
	if x := (crewKind{}).On(c, working(), StepEvent{Kind: StepAccepted, By: "orchestrator", Text: "looks done"}).Exit; x == nil || x.By != "orchestrator" || x.Plain {
		t.Errorf("accepted: %+v", x)
	}
	yours := crewPhase(CrewStepYours, "", time.Time{})
	checks := &Task{N: 4, Kind: TaskYours, Verb: TaskChecks, Step: 2}
	limit := &Task{N: 5, Kind: TaskYours, Verb: TaskTime, Step: 2}
	for _, tc := range []struct {
		name    string
		task    *Task
		text    string
		effects []string
		keep    bool
		passed  bool
		said    string
		not     bool // not its to act on
	}{
		{name: "pass it", task: checks, text: "pass it", effects: []string{EffectAnswered}, keep: true, passed: true},
		{name: "go on passes it too", task: checks, text: "Go on", effects: []string{EffectAnswered}, keep: true, passed: true},
		{name: "send it back", task: checks, text: "Send it back", effects: []string{EffectAnswered, EffectSendBack, EffectActed}},
		{name: "more time", task: limit, text: "More time", effects: []string{EffectAnswered, EffectMoreTime, EffectActed}},
		{name: "wrap up", task: limit, text: "Wrap up", effects: []string{EffectAnswered, EffectWrapUp, EffectActed}},
		{name: "not yet", task: checks, text: "Not yet", effects: []string{EffectActed}, said: "step 2 stays yours"},
		{name: "more time isn't an answer about its checks", task: checks, text: "More time", not: true},
		{name: "anything else is a decision, for the orchestrator", task: checks, text: "Drop the second check", not: true},
		{name: "a question that isn't its own", task: &Task{N: 6, Verb: TaskApprove, Step: 2}, text: "Go on", not: true},
	} {
		next := crewKind{}.On(c, yours, StepEvent{Kind: StepAnswered, By: "you", Text: tc.text, Task: tc.task})
		if next.Unhandled() != tc.not {
			t.Errorf("%s: unhandled %v, want %v (%+v)", tc.name, next.Unhandled(), tc.not, next)
			continue
		}
		if got := effectKinds(next.Effects); !slices.Equal(got, tc.effects) {
			t.Errorf("%s: effects %v, want %v", tc.name, got, tc.effects)
		}
		for _, f := range next.Effects {
			if f.Kind == EffectAnswered && (f.Task != tc.task.N || f.Keep != tc.keep) {
				t.Errorf("%s: its task answered as %+v", tc.name, f)
			}
		}
		if x := next.Exit; tc.passed != (x != nil) || x != nil && (x.By != "you" || x.Why != "passed by the user, checks as they were" || x.Plain) {
			t.Errorf("%s: exit %+v", tc.name, x)
		}
		if next.Said != tc.said {
			t.Errorf("%s: said %q, want %q", tc.name, next.Said, tc.said)
		}
	}
}

// A step reached before phases were kept is in what the marks ws kept
// then say it's in the middle of, else where it rests.
func TestCrewKind_Adopt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(m *Mission)
		phase string
	}{
		{"crew on it", nil, CrewStepWorking},
		{"ws checking it", func(m *Mission) { m.Checking = &Checking{Step: 2, N: 1, Of: 2, Until: crewNow.Add(time.Minute)} }, CrewStepChecking},
		{"ws starting its crew", func(m *Mission) { ended(m); m.Launching = &Launching{Since: crewNow} }, CrewStepStarting},
		{"the orchestrator looking, nobody on it", func(m *Mission) {
			ended(m)
			m.Orchestrating = &OrchestratorRun{Since: crewNow, Until: crewNow.Add(time.Minute)}
		}, CrewStepDeciding},
		{"the orchestrator looking beside crew at work", func(m *Mission) {
			m.Orchestrating = &OrchestratorRun{Since: crewNow, Until: crewNow.Add(time.Minute)}
		}, CrewStepWorking},
		{"its run past its time", func(m *Mission) {
			ended(m)
			m.Orchestrating = &OrchestratorRun{Since: crewNow.Add(-time.Hour), Until: crewNow.Add(-time.Minute)}
		}, CrewStepIdle},
	} {
		if p := (crewKind{}).Adopt(crewAt(t, tc.edit)); p.Name != tc.phase {
			t.Errorf("%s: adopted as %+v, want %s", tc.name, p, tc.phase)
		}
	}
}

// A step that waits for a call to start is held, whatever its kind, with
// whoever's making the call.
func TestHeldKind(t *testing.T) {
	m, st := yoursAt(t, "Work: Fix it.\n   - in: `api`\n   - only if: the cause is in the cache")
	if k, ok := KindFor(st); !ok || k != (heldKind{}) {
		t.Fatalf("a step that applies only if is %T", k)
	}
	c := StepCtx{M: m, Step: st, Now: crewNow, Done: "Step 1 is done. "}
	next := heldKind{}.Enter(c)
	if p := next.Phase; p == nil || p.Name != HeldDeciding || p.Yield.Kind != YieldAgent || len(next.Effects) != 1 || next.Effects[0].Kind != EffectHold || next.Effects[0].Text != "Step 1 is done. " {
		t.Fatalf("begins in %+v, doing %+v", next.Phase, next.Effects)
	}
	deciding := *next.Phase
	// With no run of the orchestrator's under way, it's yours.
	if next := (heldKind{}).On(c, deciding, StepEvent{Kind: StepMoved}); next.Phase == nil || next.Phase.Name != HeldYours || next.Phase.Yield.Kind != YieldAsk {
		t.Errorf("the orchestrator's off, or done: went to %+v", next.Phase)
	}
	yours := heldRests(c)
	if next := (heldKind{}).On(c, yours, StepEvent{Kind: StepMoved}); next.Phase != nil {
		t.Errorf("moved, where it was: went to %+v", next.Phase)
	}
	m.Orchestrating = &OrchestratorRun{Since: crewNow, Until: crewNow.Add(time.Minute)}
	if next := (heldKind{}).On(c, yours, StepEvent{Kind: StepWoke, Taken: true}); next.Phase == nil || next.Phase.Name != HeldDeciding || !next.Phase.Yield.Until.Equal(crewNow.Add(time.Minute)) {
		t.Errorf("the orchestrator looks: went to %+v", next.Phase)
	}
	// Nothing passes it while it's held: it's started, or skipped.
	if next := (heldKind{}).On(c, yours, StepEvent{Kind: StepAccepted, By: "you"}); next.Exit != nil {
		t.Errorf("accepted while held: %+v", next.Exit)
	}
	// Started, it's its own kind's.
	st.Record = &StageRecord{Go: &crewNow}
	if k, ok := KindFor(st); !ok || k != (crewKind{}) {
		t.Errorf("once started it's %T", k)
	}
}

// The daemon starting again: what went with the one before it is over,
// and what it runs again is waited on still.
func TestKinds_Restarted(t *testing.T) {
	restarted := StepEvent{Kind: StepRestarted}
	gone := crewAt(t, ended)
	starting := crewPhase(CrewStepStarting, "", crewNow.Add(time.Minute))
	if next := (crewKind{}).On(gone, starting, restarted); next.Phase == nil || next.Phase.Name != CrewStepIdle {
		t.Errorf("starting its crew: %+v", next.Phase)
	}
	if next := (crewKind{}).On(crewAt(t, nil), starting, restarted); next.Phase == nil || next.Phase.Name != CrewStepWorking {
		t.Errorf("starting its crew, who came up: %+v", next.Phase)
	}
	if next := (crewKind{}).On(gone, checking(), restarted); !next.Unhandled() {
		t.Errorf("checking, which is run again: %+v", next)
	}
	if next := (crewKind{}).On(gone, crewPhase(CrewStepDeciding, "", crewNow.Add(time.Minute)), restarted); !next.Unhandled() {
		t.Errorf("deciding, which is run again: %+v", next)
	}

	m, st := waitAt(t, waitOnYouCheck)
	confirming := StepPhase{Name: WaitConfirming, Yield: busyYield(crewNow), Epoch: 2, By: "you", Text: "Done"}
	next := waitKind{}.On(StepCtx{M: m, Step: st, Now: crewNow}, confirming, restarted)
	if next.Phase == nil || next.Phase.Name != WaitConfirming || next.Phase.By != "you" || !slices.Equal(effectKinds(next.Effects), []string{EffectLook}) {
		t.Errorf("a look begun as you marked a Wait done: %+v", next)
	}
	if next := (waitKind{}).On(StepCtx{M: m, Step: st, Now: crewNow}, StepPhase{Name: WaitToDo, Yield: doYou}, restarted); !next.Unhandled() {
		t.Errorf("a Wait that's yours: %+v", next)
	}

	pm, pst := yoursAt(t, "Open Pull Request\n   - in: `api`")
	next = prKind{}.On(StepCtx{M: pm, Step: pst, Now: crewNow}, prPhase(PRStepOpening, "", crewNow), restarted)
	if next.Phase == nil || next.Phase.Name != PRStepOpening || !slices.Equal(effectKinds(next.Effects), []string{EffectOpenPR}) {
		t.Errorf("opening a pull request: %+v", next)
	}
}
