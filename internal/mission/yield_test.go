package mission

import (
	"slices"
	"testing"
)

// yieldsKeepTheRule checks a case's headlines against what a yield
// promises: each says how it waits and where it was raised, and its
// court is its yield's.
func yieldsKeepTheRule(t *testing.T, name string, s Snapshot) {
	t.Helper()
	for _, h := range s.Headlines() {
		if h.Path == "" {
			t.Errorf("%s: %s has no path", name, h.Kind)
		}
		if h.Yield.Kind == "" && h.Kind != KindArchived {
			t.Errorf("%s: %s doesn't say how it waits", name, h.Kind)
		}
		if h.Court != h.Yield.Court() {
			t.Errorf("%s: %s is in court %q, its yield (%s) in %q", name, h.Kind, h.Court, h.Yield.Kind, h.Yield.Court())
		}
	}
}

func TestYield_Court(t *testing.T) {
	for kind, want := range map[YieldKind]Court{
		YieldAsk: CourtYou, YieldLook: CourtYou, YieldDo: CourtYou,
		YieldAgent: CourtAgent, YieldBusy: CourtAgent, YieldOutside: CourtOutside, "": CourtNone,
	} {
		if got := (Yield{Kind: kind}).Court(); got != want {
			t.Errorf("%q is in court %q, want %q", kind, got, want)
		}
	}
}

func TestPaths(t *testing.T) {
	if n, ok := StepOfPath("route/step:12/checking"); !ok || n != 12 {
		t.Errorf("step of route/step:12/checking = %d, %v", n, ok)
	}
	if _, ok := StepOfPath("route/passing"); ok {
		t.Error("route/passing is at no step")
	}
	if got := CrewOfPath("crew:c1,c2"); !slices.Equal(got, []string{"c1", "c2"}) {
		t.Errorf("crew of crew:c1,c2 = %v", got)
	}
	if got := (Task{N: 3, Verb: TaskReview, Step: 2}).Path(); got != "route/step:2/review" {
		t.Errorf("a step's task is at %q", got)
	}
	if got := (Task{N: 3, Verb: TaskAnswer}).Path(); got != "task:3" {
		t.Errorf("a question is at %q", got)
	}
}
