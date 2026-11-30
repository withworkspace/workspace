package mission

import (
	"slices"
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
		{"checks failing", SeenPR{Number: 5, Checks: "failure", Review: "APPROVED"}, PRStepRed},
		{"changes asked", SeenPR{Number: 5, Checks: "success", Review: "CHANGES_REQUESTED"}, PRStepRed},
		{"a conflict, whatever else", SeenPR{Number: 5, Checks: "success", Review: "APPROVED", Conflict: true}, PRStepRed},
		{"checks running", SeenPR{Number: 5, Checks: "pending"}, PRStepOpen},
		{"waiting for review", SeenPR{Number: 5, Checks: "success", Review: "REVIEW_REQUIRED"}, PRStepOpen},
		{"held by its base's rules", SeenPR{Number: 5, Checks: "success", Blocked: true}, PRStepOpen},
		{"approved, checks pass", SeenPR{Number: 5, Checks: "success", Review: "APPROVED"}, PRStepReady},
		{"checks pass, no review needed", SeenPR{Number: 5, Checks: "success"}, PRStepReady},
	} {
		if got := PRStandOf(c.pr); got != c.want {
			t.Errorf("%s: stands %q, want %q", c.name, got, c.want)
		}
	}
}

// An Open Pull Request step's phase is where ws says it stands; it's
// passed when its pull request merges.
func TestPRKind(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	m, st := yoursAt(t, "Open Pull Request\n   - in: `api`")
	c := StepCtx{M: m, Step: st, Now: now, Done: "Step 1 is done. "}

	next := prKind{}.Enter(c)
	if p := next.Phase; p == nil || p.Name != PRStepOpening || p.Yield.Kind != YieldBusy || !p.Yield.Until.Equal(now.Add(prOpenWithin)) ||
		len(next.Effects) != 1 || next.Effects[0].Kind != EffectOpenPR || next.Effects[0].Text != "Step 1 is done. " {
		t.Fatalf("begins in %+v, doing %+v", next.Phase, next.Effects)
	}
	opening := *next.Phase

	for _, c2 := range []struct {
		stand, who string
		phase      string
		yield      YieldKind
		by         string
	}{
		{PRStepWriting, "", PRStepWriting, YieldAgent, "PR writer"},
		{PRStepCrew, "c2", PRStepCrew, YieldAgent, "c2"},
		{PRStepAsking, "", PRStepAsking, YieldBusy, "ws"},
		{PRStepOpen, "", PRStepOpen, YieldOutside, "GitHub"},
		{PRStepRed, "", PRStepRed, YieldDo, ""},
		{PRStepReady, "", PRStepReady, YieldDo, ""},
		{PRStepYours, "", PRStepYours, YieldAsk, ""},
		{"", "", PRStepYours, YieldAsk, ""}, // nothing open, and nothing says why
	} {
		next := prKind{}.On(c, opening, StepEvent{Kind: StepStood, Text: c2.stand, By: c2.who})
		if p := next.Phase; p == nil || p.Name != c2.phase || p.Yield.Kind != c2.yield || p.Yield.Who != c2.by || next.Exit != nil {
			t.Errorf("stood %q: went to %+v, want %s (%s %q)", c2.stand, p, c2.phase, c2.yield, c2.by)
		}
	}
	// Said to stand where it is, it stays: its phase isn't begun again.
	open, _ := prPhase(PRStepOpen, "", now)
	if next := (prKind{}).On(c, open, StepEvent{Kind: StepStood, Text: PRStepOpen}); next.Phase != nil {
		t.Errorf("stood where it was: went to %+v", next.Phase)
	}
	crew, _ := prPhase(PRStepCrew, "c2", now)
	if next := (prKind{}).On(c, crew, StepEvent{Kind: StepStood, Text: PRStepCrew, By: "c3"}); next.Phase == nil || next.Phase.Yield.Who != "c3" {
		t.Errorf("other crew at it: went to %+v", next.Phase)
	}

	// Merged: passed, by what happened, and what was asked of it is moot.
	merged := prKind{}.On(c, open, StepEvent{Kind: StepPRMerged, Text: "api/fix"})
	if x := merged.Exit; x == nil || x.By != "ws" || x.Why != "api/fix's pull request merged" || !x.Plain || x.Settled != "pull request merged" ||
		!slices.Equal(effectKinds(x.After), []string{EffectUnask}) {
		t.Errorf("merged: %+v", merged.Exit)
	}
	if x := (prKind{}).On(c, open, StepEvent{Kind: StepAccepted, By: "orchestrator", Text: "merged by hand"}).Exit; x == nil || x.By != "orchestrator" || x.Plain {
		t.Errorf("accepted: %+v", x)
	}

	// Time: opening that was lost is done again, and a pull request GitHub
	// has said nothing of waits there.
	if next := (prKind{}).On(c, opening, StepEvent{Kind: StepTick, Now: now.Add(time.Minute)}); next.Phase != nil || next.Effects != nil {
		t.Errorf("opening, within its time: %+v", next)
	}
	late := now.Add(prOpenWithin + time.Second)
	if next := (prKind{}).On(c, opening, StepEvent{Kind: StepTick, Now: late}); next.Phase == nil || next.Phase.Name != PRStepOpening ||
		!next.Phase.Yield.Until.Equal(late.Add(prOpenWithin)) || !slices.Equal(effectKinds(next.Effects), []string{EffectOpenPR}) {
		t.Errorf("opening, past its time: %+v", next)
	}
	asking, _ := prPhase(PRStepAsking, "", now)
	if next := (prKind{}).On(c, asking, StepEvent{Kind: StepTick, Now: late}); next.Phase == nil || next.Phase.Name != PRStepOpen {
		t.Errorf("asking, past its time: %+v", next)
	}
	if next := (prKind{}).On(c, open, StepEvent{Kind: StepTick, Now: late.Add(48 * time.Hour)}); next.Phase != nil {
		t.Errorf("open, however long: %+v", next)
	}

	// Adopted where its records show it stands.
	c.Stand = PRStepRed
	if p := (prKind{}).Adopt(c); p.Name != PRStepRed || p.Yield.Kind != YieldDo {
		t.Errorf("adopted as %+v", p)
	}
}
