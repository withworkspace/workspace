package mission

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Where a pull request stands, as GitHub was last seen to say.
func TestPRStandOf(t *testing.T) {
	for _, c := range []struct {
		name string
		pr   SeenPR
		want string
	}{
		{"nothing seen of it yet", SeenPR{Number: 5}, PRStepAsking},
		{"asked, and it needs neither a review nor checks", SeenPR{Number: 5, Asked: true}, PRStepReady},
		{"asked, and it's still a draft waiting on nothing", SeenPR{Number: 5, Asked: true, Draft: true}, PRStepReady},
		{"checks failing", SeenPR{Number: 5, Checks: "failure", Review: "APPROVED"}, PRStepRed},
		{"changes asked", SeenPR{Number: 5, Checks: "success", Review: "CHANGES_REQUESTED"}, PRStepRed},
		{"a conflict, whatever else", SeenPR{Number: 5, Checks: "success", Review: "APPROVED", Conflict: true}, PRStepRed},
		{"checks running", SeenPR{Number: 5, Checks: "pending"}, PRStepOpen},
		{"waiting for review", SeenPR{Number: 5, Checks: "success", Review: "REVIEW_REQUIRED"}, PRStepOpen},
		{"held by its base's rules", SeenPR{Number: 5, Checks: "success", Blocked: true}, PRStepOpen},
		{"GitHub still working out whether it merges", SeenPR{Number: 5, Asked: true, Unknown: true}, PRStepOpen},
		{"approved, checks pass", SeenPR{Number: 5, Checks: "success", Review: "APPROVED"}, PRStepReady},
		{"checks pass, no review needed", SeenPR{Number: 5, Checks: "success"}, PRStepReady},
	} {
		if got := PRStandOf(c.pr); got != c.want {
			t.Errorf("%s: stands %q, want %q", c.name, got, c.want)
		}
	}
}

// An Open Pull Request step rests where the mission's record puts it;
// it's passed when its pull request merges.
func TestPRKind(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	at := func(edit func(m *Mission)) StepCtx {
		m, st := yoursAt(t, "Open Pull Request\n   - in: `api`")
		m.Capsules = []Capsule{{Repo: "api", Name: "fix"}, {Repo: "web", Name: "fix"}}
		if edit != nil {
			edit(m)
		}
		return StepCtx{M: m, Step: st, Now: now, Done: "Step 1 is done. ", Capsules: []string{"api/fix"}}
	}
	seen := func(p SeenPR) func(m *Mission) { return func(m *Mission) { m.Capsules[0].SeenPR = &p } }

	c := at(nil)
	next := prKind{}.Enter(c)
	if p := next.Phase; p == nil || p.Name != PRStepOpening || p.Yield.Kind != YieldBusy || !p.Yield.Until.Equal(now.Add(prOpenWithin)) ||
		len(next.Effects) != 1 || next.Effects[0].Kind != EffectOpenPR || next.Effects[0].Text != "Step 1 is done. " {
		t.Fatalf("begins in %+v, doing %+v", next.Phase, next.Effects)
	}
	opening := *next.Phase

	for _, tc := range []struct {
		name  string
		edit  func(m *Mission)
		phase string
		yield YieldKind
		who   string
	}{
		{"asked of you", func(m *Mission) { m.Tasks = []Task{{N: 1, Kind: TaskYours, Verb: TaskApprove, Step: 2}} }, PRStepYours, YieldAsk, ""},
		{"being written", func(m *Mission) { m.WritingPRs = []WritingPR{{Capsule: "api/fix", Step: 2, Since: now}} }, PRStepWriting, YieldAgent, "PR writer"},
		{"crew at work in its capsule", func(m *Mission) { m.Crew = []Crew{{ID: "c2", Capsule: "api/fix", Started: now}} }, PRStepCrew, YieldAgent, "c2"},
		{"crew at work elsewhere", func(m *Mission) {
			m.Crew = []Crew{{ID: "c2", Capsule: "web/fix", Started: now}}
			m.Capsules[0].SeenPR = &SeenPR{Number: 5, Checks: "pending"}
		}, PRStepOpen, YieldOutside, "GitHub"},
		{"open, nothing known of it", seen(SeenPR{Number: 5}), PRStepAsking, YieldBusy, "ws"},
		{"checks running", seen(SeenPR{Number: 5, Checks: "pending"}), PRStepOpen, YieldOutside, "GitHub"},
		{"checks failing", seen(SeenPR{Number: 5, Checks: "failure"}), PRStepRed, YieldDo, ""},
		{"checks failing, the orchestrator looking", func(m *Mission) {
			m.Capsules[0].SeenPR = &SeenPR{Number: 5, Checks: "failure"}
			m.Orchestrating = &OrchestratorRun{For: "a change to a PR", Since: now.Add(-time.Second), Until: now.Add(time.Minute)}
		}, PRStepDeciding, YieldAgent, RoleOrchestrator},
		{"checks failing, the orchestrator's run past its time", func(m *Mission) {
			m.Capsules[0].SeenPR = &SeenPR{Number: 5, Checks: "failure"}
			m.Orchestrating = &OrchestratorRun{For: "a change to a PR", Since: now.Add(-time.Hour), Until: now.Add(-time.Minute)}
		}, PRStepRed, YieldDo, ""},
		{"ready to merge, the orchestrator looking at something else", func(m *Mission) {
			m.Capsules[0].SeenPR = &SeenPR{Number: 5, Checks: "success", Review: "APPROVED"}
			m.Orchestrating = &OrchestratorRun{For: "c1 (done)", Since: now.Add(-time.Second), Until: now.Add(time.Minute)}
		}, PRStepReady, YieldDo, ""},
		{"ready to merge", seen(SeenPR{Number: 5, Checks: "success", Review: "APPROVED"}), PRStepReady, YieldDo, ""},
		{"another capsule's pull request isn't its own", func(m *Mission) { m.Capsules[1].SeenPR = &SeenPR{Number: 9, Checks: "failure"} }, PRStepYours, YieldAsk, ""},
		{"nothing open, and nothing says why", nil, PRStepYours, YieldAsk, ""},
		{"merged, and not yet passed", seen(SeenPR{Number: 5, Merged: true}), PRStepYours, YieldAsk, ""},
	} {
		c := at(tc.edit)
		if p := prRests(c); p.Name != tc.phase || p.Yield.Kind != tc.yield || p.Yield.Who != tc.who {
			t.Errorf("%s: rests in %+v, want %s (%s %q)", tc.name, p, tc.phase, tc.yield, tc.who)
		}
		// Opened, or said to have moved, it's there; while ws is opening
		// it, what moves isn't what it waits on.
		if next := (prKind{}).On(c, opening, StepEvent{Kind: StepPROpened}); next.Phase == nil || next.Phase.Name != tc.phase {
			t.Errorf("%s: opened, went to %+v", tc.name, next.Phase)
		}
		if next := (prKind{}).On(c, opening, StepEvent{Kind: StepMoved}); !next.Unhandled() {
			t.Errorf("%s: moved while opening: %+v", tc.name, next)
		}
		if next := (prKind{}).On(c, prRests(c), StepEvent{Kind: StepMoved}); next.Phase != nil {
			t.Errorf("%s: moved, where it was: went to %+v", tc.name, next.Phase)
		}
	}
	// Red while the orchestrator looks, it's the orchestrator's; its run
	// past the time it had, with nothing written since, it's yours at the
	// next tick.
	looking := at(func(m *Mission) {
		m.Capsules[0].SeenPR = &SeenPR{Number: 5, Checks: "failure"}
		m.Orchestrating = &OrchestratorRun{For: "a change to a PR", Since: now.Add(-time.Second), Until: now.Add(time.Minute)}
	})
	deciding := prRests(looking)
	if deciding.Name != PRStepDeciding || !deciding.Yield.Until.Equal(now.Add(time.Minute)) {
		t.Fatalf("red, the orchestrator looking: %+v", deciding)
	}
	if next := (prKind{}).On(looking, deciding, StepEvent{Kind: StepTick, Now: now.Add(30 * time.Second)}); next.Phase != nil {
		t.Errorf("a tick within its time: %+v", next.Phase)
	}
	looking.Now = now.Add(2 * time.Minute)
	if next := (prKind{}).On(looking, deciding, StepEvent{Kind: StepTick, Now: looking.Now}); next.Phase == nil || next.Phase.Name != PRStepRed {
		t.Errorf("a tick past its time: %+v", next.Phase)
	}

	// Asked to merge it, it's ws's: merging, till its merge passes the
	// step or it comes back with why not. What moves around it meanwhile
	// isn't what it waits on, nor is a daemon starting: what's to be sent
	// is kept. Nothing heard in the time it has, it's where it stood.
	ready := at(seen(SeenPR{Number: 5, Asked: true, Checks: "success", Review: "APPROVED"}))
	asked := (prKind{}).On(ready, prRests(ready), StepEvent{Kind: StepMergeAsked, By: "you", Text: "api#5", Said: "abc123"})
	if p := asked.Phase; p == nil || p.Name != PRStepMerging || p.Yield.Kind != YieldBusy || p.Text != "api#5" || p.By != "you" ||
		!p.Yield.Until.Equal(now.Add(prMergeWithin)) || asked.Said != "Merging api#5." || len(asked.Effects) != 2 ||
		asked.Effects[1].Kind != EffectMerge || asked.Effects[1].Text != "api#5" || asked.Effects[1].Why != "abc123" {
		t.Fatalf("asked to merge: %+v, doing %+v, saying %q", asked.Phase, asked.Effects, asked.Said)
	}
	merging := *asked.Phase
	for _, e := range []StepEvent{{Kind: StepMoved}, {Kind: StepRestarted}, {Kind: StepMergeAsked, By: "you", Text: "api#5"}, {Kind: StepTick, Now: now.Add(time.Minute)}} {
		if next := (prKind{}).On(ready, merging, e); !next.Unhandled() {
			t.Errorf("%s while merging: %+v", e.Kind, next)
		}
	}
	if next := (prKind{}).On(ready, merging, StepEvent{Kind: StepPRMerged, Text: "api/fix"}); next.Exit == nil || next.Exit.By != "ws" {
		t.Errorf("merged while merging: %+v", next)
	}
	for _, e := range []StepEvent{{Kind: StepMergeFailed, Text: "the branch has moved."}, {Kind: StepTick, Now: now.Add(prMergeWithin + time.Second)}} {
		next := (prKind{}).On(ready, merging, e)
		if next.Phase == nil || next.Phase.Name != PRStepReady || len(next.Effects) != 1 || next.Effects[0].Kind != EffectLog {
			t.Errorf("%s while merging: %+v, doing %+v", e.Kind, next.Phase, next.Effects)
		}
	}
	if next := (prKind{}).On(ready, merging, StepEvent{Kind: StepMergeFailed, Text: "the branch has moved."}); next.Effects[0].Text != "api#5 wasn't merged: the branch has moved" {
		t.Errorf("not merged, the log says %q", next.Effects[0].Text)
	}
	if next := (prKind{}).On(ready, merging, StepEvent{Kind: StepSettled}); next.Phase == nil || next.Phase.Name != PRStepReady || len(next.Effects) != 0 {
		t.Errorf("sent, and not merged yet: %+v", next)
	}
	if next := (prKind{}).On(ready, prRests(ready), StepEvent{Kind: StepMergeFailed, Text: "no"}); !next.Unhandled() {
		t.Errorf("not merged, when it wasn't merging: %+v", next)
	}

	// Its draft being marked ready is ws's for the moment GitHub takes,
	// then where it stands.
	draft := at(seen(SeenPR{Number: 5, Asked: true, Draft: true, Checks: "success"}))
	marking := (prKind{}).On(draft, prRests(draft), StepEvent{Kind: StepReadyAsked, By: "you", Text: "api#5"})
	if p := marking.Phase; p == nil || p.Name != PRStepReadying || p.Yield.Kind != YieldBusy || p.Text != "api#5" || !p.Yield.Until.Equal(now.Add(prReadyWithin)) {
		t.Fatalf("asked to mark it ready: %+v", marking.Phase)
	}
	if next := (prKind{}).On(draft, *marking.Phase, StepEvent{Kind: StepMoved}); !next.Unhandled() {
		t.Errorf("moved while marking ready: %+v", next)
	}
	for _, e := range []StepEvent{{Kind: StepSettled}, {Kind: StepRestarted}, {Kind: StepTick, Now: now.Add(prReadyWithin + time.Second)}} {
		if next := (prKind{}).On(draft, *marking.Phase, e); next.Phase == nil || next.Phase.Name != prRests(draft).Name {
			t.Errorf("%s while marking ready: %+v", e.Kind, next.Phase)
		}
	}

	// The most pressing of several pull requests' standings is its.
	two := at(func(m *Mission) {
		m.Capsules[0].SeenPR, m.Capsules[1].SeenPR = &SeenPR{Number: 5, Checks: "pending"}, &SeenPR{Number: 9, Checks: "failure"}
	})
	two.Capsules = []string{"api/fix", "web/fix"}
	if p := prRests(two); p.Name != PRStepRed {
		t.Errorf("one waiting, one red: rests in %+v", p)
	}

	// Merged: passed, by what happened, and what was asked of it is moot.
	open := prPhase(PRStepOpen, "", now)
	merged := prKind{}.On(c, open, StepEvent{Kind: StepPRMerged, Text: "api/fix"})
	if x := merged.Exit; x == nil || x.By != "ws" || x.Why != "api/fix's pull request merged" || !x.Plain || x.Settled != "pull request merged" ||
		!slices.Equal(effectKinds(x.After), []string{EffectUnask}) {
		t.Errorf("merged: %+v", merged.Exit)
	}
	if x := (prKind{}).On(c, open, StepEvent{Kind: StepAccepted, By: "orchestrator", Text: "merged by hand"}).Exit; x == nil || x.By != "orchestrator" || x.Plain {
		t.Errorf("accepted: %+v", x)
	}
	if x := (prKind{}).On(c, open, StepEvent{Kind: StepPassed, By: "ws", Text: "pull requests merged, in every repo"}).Exit; x == nil || !x.Plain {
		t.Errorf("every run merged: %+v", x)
	}

	// Time: opening that was lost is done again, and a pull request GitHub
	// has said nothing of waits there.
	if next := (prKind{}).On(c, opening, StepEvent{Kind: StepTick, Now: now.Add(time.Minute)}); !next.Unhandled() {
		t.Errorf("opening, within its time: %+v", next)
	}
	late := now.Add(prOpenWithin + time.Second)
	if next := (prKind{}).On(c, opening, StepEvent{Kind: StepTick, Now: late}); next.Phase == nil || next.Phase.Name != PRStepOpening ||
		!next.Phase.Yield.Until.Equal(late.Add(prOpenWithin)) || !slices.Equal(effectKinds(next.Effects), []string{EffectOpenPR}) {
		t.Errorf("opening, past its time: %+v", next)
	}
	asking := prPhase(PRStepAsking, "", now)
	if next := (prKind{}).On(c, asking, StepEvent{Kind: StepTick, Now: late}); next.Phase == nil || next.Phase.Name != PRStepOpen {
		t.Errorf("asking, past its time: %+v", next)
	}
	if next := (prKind{}).On(c, open, StepEvent{Kind: StepTick, Now: late.Add(48 * time.Hour)}); !next.Unhandled() {
		t.Errorf("open, however long: %+v", next)
	}

	// Adopted where its record puts it.
	if p := (prKind{}).Adopt(at(seen(SeenPR{Number: 5, Checks: "failure"}))); p.Name != PRStepRed || p.Yield.Kind != YieldDo {
		t.Errorf("adopted as %+v", p)
	}
}

// A pull request GitHub has said nothing of, once it's waited its time
// for that, waits there: it isn't asked after again each time something
// moves.
func TestPRKind_AskingGivesWayOnce(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m, st := yoursAt(t, "Open Pull Request\n   - in: `api`")
	m.Capsules = []Capsule{{Repo: "api", Name: "fix", SeenPR: &SeenPR{Number: 5}}}
	c := StepCtx{M: m, Step: st, Now: now, Capsules: []string{"api/fix"}}
	open := prPhase(PRStepOpen, "", now)
	if next := (prKind{}).On(c, open, StepEvent{Kind: StepMoved}); next.Phase != nil {
		t.Errorf("moved, still nothing known: went to %+v", next.Phase)
	}
	m.Capsules[0].SeenPR.Checks = "failure"
	if next := (prKind{}).On(c, open, StepEvent{Kind: StepMoved}); next.Phase == nil || next.Phase.Name != PRStepRed {
		t.Errorf("moved, its checks failing: went to %+v", next.Phase)
	}
}

// At an Open Pull Request step, what's kept follows the pull request as
// ws last saw it, and what's shown is GitHub's word now: where they
// differ only by that, the step is behind, not wrong; where they'd differ
// as last seen too, they disagree.
func TestMachineOf_BehindGitHub(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	at := func(seen SeenPR, kept StepPhase, live PRFacts) Machine {
		m, st := yoursAt(t, "Open Pull Request\n   - in: `api`")
		m.Capsules = []Capsule{{Repo: "api", Name: "fix", SeenPR: &seen}}
		started := now.Add(-time.Hour)
		recordFor(m, m.Plan.Stages(), m.Plan.Stages()[0]).Accepted = &started
		r := recordFor(m, m.Plan.Stages(), st.Stage)
		kept.Epoch, kept.Since = 1, now.Add(-time.Minute)
		r.Started, r.In, r.Phase = &started, []string{"api/fix"}, &kept
		live.Capsule, live.Ref = "api/fix", "api#5"
		return MachineOf(Snapshot{M: m, State: Active, Now: now, PRs: []PRFacts{live}})
	}
	running := SeenPR{Number: 5, Asked: true, Checks: "pending"}
	// Its checks were running when ws last looked, and have passed since.
	mc := at(running, prPhase(PRStepOpen, "", now), PRFacts{Checks: "success"})
	if got := problemKinds(mc); !slices.Equal(got, []string{ProblemBehind}) || mc.Problems[0].Wrong() ||
		!strings.Contains(mc.Problems[0].Text, "kept as open (outside), as its pull request was last seen; GitHub now says merge (do)") {
		t.Errorf("checks passed since ws looked: %+v", mc.Problems)
	}
	// Asked to merge, it reads as ws's while GitHub still says ready,
	// and once the merge is past its time, as GitHub says.
	ready := SeenPR{Number: 5, Asked: true, Checks: "success"}
	mc = at(ready, prPhase(PRStepMerging, "api#5", now), PRFacts{Checks: "success"})
	if mc.Route.Text != "Merging api#5" || mc.Route.Yield.Kind != YieldBusy || len(mc.Problems) != 0 {
		t.Errorf("merging: route %+v, problems %+v", mc.Route, mc.Problems)
	}
	late := prPhase(PRStepMerging, "api#5", now.Add(-time.Hour))
	mc = at(ready, late, PRFacts{Checks: "success"})
	if mc.Route.Name != string(KindMerge) || !slices.Equal(problemKinds(mc), []string{ProblemOverdue}) {
		t.Errorf("merging, past its time: route %+v, problems %+v", mc.Route, mc.Problems)
	}

	// Kept as ready though its checks were seen running: that's wrong
	// whatever GitHub says now.
	mc = at(running, prPhase(PRStepReady, "", now), PRFacts{Checks: "pending"})
	if got := problemKinds(mc); !slices.Equal(got, []string{ProblemDrift}) || !mc.Problems[0].Wrong() {
		t.Errorf("kept as ready, seen running: %+v", mc.Problems)
	}
	// As seen, and as GitHub says now: nothing to say.
	mc = at(running, prPhase(PRStepOpen, "", now), PRFacts{Checks: "pending"})
	if len(mc.Problems) != 0 {
		t.Errorf("as seen: %+v", mc.Problems)
	}
}
