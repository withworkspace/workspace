package ops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/config"
	"github.com/withworkspace/workspace/internal/github"
	"github.com/withworkspace/workspace/internal/mission"
	"github.com/withworkspace/workspace/internal/notification"
	"github.com/withworkspace/workspace/internal/outbox"
	"github.com/withworkspace/workspace/internal/pulls"
	"github.com/withworkspace/workspace/internal/ref"
)

// mergeGitHub is a GitHub with frontend's open pull requests (yours), its
// stacks and how it merges, which remembers what was merged, set to merge
// by itself and deleted.
type mergeGitHub struct {
	github.Stub
	prs      []*github.PR
	stacks   []github.Stack
	settings github.MergeSettings
	answer   github.Merging // what a merge answers (merged, by default)
	later    github.Merging // what asking how it's going answers

	merged  []string // #n head method
	auto    []string // #n on|off head method
	deleted []string
}

func readyPR(n int, branch, base string) *github.PR {
	return &github.PR{Number: n, Title: fmt.Sprintf("Change %d", n), State: "OPEN", Author: "you", URL: fmt.Sprintf("u/%d", n),
		HeadRefName: branch, BaseRefName: base, HeadRefOid: fmt.Sprintf("h%d", n),
		ReviewDecision: "APPROVED", StatusRollup: "success", Mergeable: "MERGEABLE", MergeState: "CLEAN"}
}

func mergeFixture(t *testing.T, prs ...*github.PR) (*Workspace, *mergeGitHub) {
	t.Helper()
	w, _ := fixture(t, "")
	gh := &mergeGitHub{prs: prs, settings: github.MergeSettings{Methods: []string{github.MethodSquash, github.MethodMerge}, AutoMerge: true},
		answer: github.Merging{ID: "m1", Status: github.MergeMerged}}
	find := func(n int) *github.PR {
		for _, p := range gh.prs {
			if p.Number == n {
				return p
			}
		}
		return nil
	}
	gh.PRFromNumberFn = func(org, repo string, n int) (*github.PR, error) {
		if p := find(n); p != nil {
			c := *p
			return &c, nil
		}
		return nil, fmt.Errorf("no PR #%d", n)
	}
	gh.OpenPRsFn = func(org, repo string) ([]github.PR, error) {
		var out []github.PR
		for _, p := range gh.prs {
			out = append(out, *p)
		}
		return out, nil
	}
	gh.StacksForRepoFn = func(org, repo string) ([]github.Stack, error) { return gh.stacks, nil }
	gh.MergeSettingsFn = func(org, repo string) (github.MergeSettings, error) { return gh.settings, nil }
	gh.MergePRFn = func(org, repo string, n int, ask github.MergeAsk) (github.Merging, error) {
		gh.merged = append(gh.merged, fmt.Sprintf("#%d %s %s", n, ask.Head, ask.Method))
		return gh.answer, nil
	}
	gh.MergeStatusFn = func(org, repo string, n int, id string) (github.Merging, error) { return gh.later, nil }
	gh.SetAutoMergeFn = func(org, repo string, n int, on bool, ask github.MergeAsk) error {
		gh.auto = append(gh.auto, strings.TrimSpace(fmt.Sprintf("#%d %v %s %s", n, on, ask.Head, ask.Method)))
		return nil
	}
	gh.DeleteBranchFn = func(org, repo, branch string) error { gh.deleted = append(gh.deleted, branch); return nil }
	w.opts.GitHub = gh
	w.opts.Reviews = &pulls.Service{Root: w.Root(), GitHub: gh,
		Remote: func(repo string) ref.Remote { return ref.Remote{Owner: "acme", Name: repo} },
		Repos:  func() []string { return []string{"frontend"} }}
	return w, gh
}

// A pull request ready to merge merges by the repo's method, at the
// commit ws showed, and its branch goes once it has.
func TestMergePR_ReadyMergesAsShown(t *testing.T) {
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"))
	out, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gh.merged, []string{"#5 h5 squash"}) || !slices.Equal(gh.deleted, []string{"fix"}) {
		t.Fatalf("merged %v, deleted %v", gh.merged, gh.deleted)
	}
	if out.String() != "Merged frontend#5, squashed." {
		t.Errorf("said %q", out)
	}
}

// What's merged is what you looked at: a branch pushed to since isn't.
func TestMergePR_RefusedWhenItsMoved(t *testing.T) {
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"))
	_, err := w.MergePR("frontend", 5, MergeAsk{Head: "older"}, AsYou)
	refusedWith(t, err, "moved")
	if len(gh.merged) > 0 {
		t.Fatalf("merged %v", gh.merged)
	}
}

// Merging is yours: crew and the orchestrator are told so.
func TestMergePR_Yours(t *testing.T) {
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"))
	_, err := w.MergePR("frontend", 5, MergeAsk{}, AsCrew("c1"))
	refusedWith(t, err, "merge-is-yours")
	_, err = w.MergePR("frontend", 5, MergeAsk{}, AsOrchestrator)
	refusedWith(t, err, "merge-is-yours")
	if len(gh.merged) > 0 {
		t.Fatalf("merged %v", gh.merged)
	}
}

// One its base's rules still hold isn't merged, though an admin could go
// round them: it can be left to merge by itself once they let it. One
// that needs work can't be.
func TestMergePR_HeldWaitsOrIsRefused(t *testing.T) {
	blocked := readyPR(5, "fix", "main")
	blocked.ReviewDecision, blocked.MergeState = "", "BLOCKED"
	failing := readyPR(6, "other", "main")
	failing.StatusRollup = "failure"
	w, gh := mergeFixture(t, blocked, failing)

	_, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	refusedWith(t, err, "not-ready")
	if err == nil || err.Error() != "frontend#5 cannot merge yet: it is waiting for a required review. Use Merge when ready to merge once it can" {
		t.Errorf("err = %v", err)
	}
	out, err := w.MergePR("frontend", 5, MergeAsk{When: MergeReady}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "on" || !slices.Equal(gh.auto, []string{"#5 true h5 squash"}) {
		t.Fatalf("status %q, auto %v", out.Status, gh.auto)
	}

	_, err = w.MergePR("frontend", 6, MergeAsk{When: MergeReady}, AsYou)
	refusedWith(t, err, "not-waiting")
	_, err = w.MergePR("frontend", 6, MergeAsk{}, AsYou)
	refusedWith(t, err, "not-ready")

	gh.settings.AutoMerge = false
	w.mergeKept = keptMergeSettings{}
	_, err = w.MergePR("frontend", 5, MergeAsk{When: MergeReady}, AsYou)
	refusedWith(t, err, "no-auto-merge")
	if len(gh.merged) > 0 {
		t.Fatalf("merged %v", gh.merged)
	}
}

// Merge when ready, of one that's ready, merges it now; off stops one
// merging by itself.
func TestMergePR_WhenReadyAndOff(t *testing.T) {
	set := readyPR(6, "other", "main")
	set.StatusRollup, set.AutoMergeRequest = "pending", &github.AutoMerge{EnabledAt: "t"}
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"), set)
	if _, err := w.MergePR("frontend", 5, MergeAsk{When: MergeReady}, AsYou); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gh.merged, []string{"#5 h5 squash"}) {
		t.Fatalf("merged %v", gh.merged)
	}
	out, err := w.MergePR("frontend", 6, MergeAsk{When: MergeOff}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "off" || !slices.Equal(gh.auto, []string{"#6 false"}) {
		t.Fatalf("status %q, auto %v", out.Status, gh.auto)
	}
	_, err = w.MergePR("frontend", 5, MergeAsk{When: MergeOff}, AsYou)
	refusedWith(t, err, "not-set")
}

// The method is the repo's: squash where it allows it, else the one it
// does; ws.toml's, where the repo allows that.
func TestMergePR_Method(t *testing.T) {
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"), readyPR(6, "other", "main"), readyPR(7, "third", "main"))
	gh.settings.Methods = []string{github.MethodMerge, github.MethodRebase}
	if _, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou); err != nil {
		t.Fatal(err)
	}
	w.Config().Repos = map[string]config.RepoConfig{"frontend": {Merge: "rebase"}}
	if _, err := w.MergePR("frontend", 6, MergeAsk{}, AsYou); err != nil {
		t.Fatal(err)
	}
	w.Config().Repos = map[string]config.RepoConfig{"frontend": {Merge: "squash"}}
	out, err := w.MergePR("frontend", 7, MergeAsk{}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gh.merged, []string{"#5 h5 merge", "#6 h6 rebase", "#7 h7 merge"}) {
		t.Fatalf("merged %v", gh.merged)
	}
	if !strings.Contains(out.String(), "does not allow squash merges") {
		t.Errorf("said %q", out)
	}
}

// A stack merges whole, asked of its top, once every layer's ready; a
// layer below is never merged alone.
func TestMergePR_StackWhole(t *testing.T) {
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"), readyPR(6, "fix-2", "fix"))
	gh.stacks = []github.Stack{{Number: 3, Base: "main", Open: true, PRs: []github.StackPR{
		{Number: 5, State: "open", HeadRef: "fix", HeadSHA: "h5"}, {Number: 6, State: "open", HeadRef: "fix-2", HeadSHA: "h6"}}}}

	_, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	refusedWith(t, err, "stack-layer")
	out, err := w.MergePR("frontend", 6, MergeAsk{}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gh.merged, []string{"#6 h6 squash"}) || out.Stack != 3 || !slices.Equal(out.Below, []int{5}) {
		t.Fatalf("merged %v, stack %d below %v", gh.merged, out.Stack, out.Below)
	}
	slices.Sort(gh.deleted)
	if !slices.Equal(gh.deleted, []string{"fix", "fix-2"}) {
		t.Errorf("deleted %v", gh.deleted)
	}
	if out.String() != "Merged stack 3 (frontend#5 and #6), squashed." {
		t.Errorf("said %q", out)
	}
}

func TestMergePR_StackNotReady(t *testing.T) {
	below := readyPR(5, "fix", "main")
	below.ReviewDecision = "REVIEW_REQUIRED"
	w, gh := mergeFixture(t, below, readyPR(6, "fix-2", "fix"))
	gh.stacks = []github.Stack{{Number: 3, Base: "main", Open: true, PRs: []github.StackPR{
		{Number: 5, State: "open", HeadRef: "fix"}, {Number: 6, State: "open", HeadRef: "fix-2"}}}}
	_, err := w.MergePR("frontend", 6, MergeAsk{}, AsYou)
	refusedWith(t, err, "stack-not-ready")
	_, err = w.MergePR("frontend", 6, MergeAsk{When: MergeReady}, AsYou)
	refusedWith(t, err, "stack-not-ready")
	if len(gh.merged) > 0 {
		t.Fatalf("merged %v", gh.merged)
	}
}

// A chain ws worked out (one pull request on another's branch) isn't a
// GitHub stack, and isn't merged in part.
func TestMergePR_ChainRefused(t *testing.T) {
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"), readyPR(6, "on-fix", "fix"))
	_, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	refusedWith(t, err, "chain")
	if len(gh.merged) > 0 {
		t.Fatalf("merged %v", gh.merged)
	}
}

// A branch is kept where the repo deletes it itself, and where another
// open pull request is based on it (two on it, each a row of its own).
func TestMergePR_BranchesKept(t *testing.T) {
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"), readyPR(6, "on-fix", "fix"), readyPR(7, "also-on-fix", "fix"))
	out, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if len(gh.deleted) > 0 || !strings.Contains(out.String(), "is based on it") {
		t.Fatalf("deleted %v, said %q", gh.deleted, out)
	}

	w, gh = mergeFixture(t, readyPR(5, "fix", "main"))
	gh.settings.DeleteBranch = true
	if _, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou); err != nil {
		t.Fatal(err)
	}
	if len(gh.deleted) > 0 {
		t.Fatalf("deleted %v", gh.deleted)
	}
}

// A merge GitHub does in the background is followed, from a command,
// till it's done: its branch goes then.
func TestMergePR_PendingFollowed(t *testing.T) {
	was := followMergeEvery
	followMergeEvery = time.Millisecond
	t.Cleanup(func() { followMergeEvery = was })
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"))
	gh.answer = github.Merging{ID: "m1", Status: github.MergePending}
	gh.later = github.Merging{ID: "m1", Status: github.MergeMerged}
	out, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != github.MergeMerged || !slices.Equal(gh.deleted, []string{"fix"}) {
		t.Fatalf("status %q, deleted %v", out.Status, gh.deleted)
	}
}

// missionMergeFixture is mergeFixture with a mission ("cache") whose
// capsule frontend/fix has the open pull request #5, and #6 open on
// another branch, which isn't the mission's. The PR cache has had
// GitHub's answer, as the daemon's has once a page has read.
func missionMergeFixture(t *testing.T) (*Workspace, *mergeGitHub) {
	t.Helper()
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"), readyPR(6, "other", "main"))
	if err := os.MkdirAll(filepath.Join(w.WS().RepoDir("frontend"), "fix"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Attach("cache", "frontend", "fix", false, AsYou); err != nil {
		t.Fatal(err)
	}
	gh.PRsForRepoFn = func(org, repo string) ([]github.PR, error) { return gh.OpenPRsFn(org, repo) }
	w.opts.PRs = NewPRCache()
	w.opts.PRs.Get(w.WS(), gh, []string{"frontend"})
	return w, gh
}

// The mission's own pull request merges from its page, at the commit
// the page showed.
func TestMergeMissionPR_Own(t *testing.T) {
	w, gh := missionMergeFixture(t)
	d, err := w.Mission("cache")
	if err != nil {
		t.Fatal(err)
	}
	if pr := d.Capsules[0].PR; pr == nil || pr.Number != 5 {
		t.Fatalf("the mission's page shows %+v, not frontend#5", pr)
	}
	// Not at a step of its own: while GitHub's asked, its capsule is
	// marked as being merged, and the mission reads as ws's.
	merge := gh.MergePRFn
	var during mission.Headline
	gh.MergePRFn = func(org, repo string, n int, ask github.MergeAsk) (github.Merging, error) {
		during = leadOf(t, w)
		return merge(org, repo, n, ask)
	}
	out, err := w.MergeMissionPR("cache", "frontend#5", MergeNow, AsYou)
	if r := (*Refused)(nil); errors.As(err, &r) {
		t.Fatalf("refused %s: %v", r.Code, err)
	} else if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(gh.merged, []string{"#5 h5 squash"}) {
		t.Fatalf("merged %v", gh.merged)
	}
	if during.Text != "Merging frontend#5" || during.Court != mission.CourtAgent {
		t.Errorf("while GitHub was asked it read %q, in court %q", during.Text, during.Court)
	}
	if m := mustLoad(t, w, "cache"); m.Capsules[0].Merging != nil {
		t.Errorf("merged, and still marked as merging: %v", m.Capsules[0].Merging)
	}
	if out.String() != "Merged frontend#5, squashed." {
		t.Errorf("said %q", out)
	}
}

// A capsule's review offers to merge its pull request as its mission's
// page does: once it's ready, but not a draft, nor one ws is already
// having merged.
func TestCapsuleMergeOffer(t *testing.T) {
	w, _ := missionMergeFixture(t)
	d, err := w.Mission("cache")
	if err != nil {
		t.Fatal(err)
	}
	c, now := d.Capsules[0], time.Now()
	if got := c.MergeOffer(now); got != mission.OfferMerge {
		t.Fatalf("frontend#5, ready, offers %q", got)
	}
	until := now.Add(time.Minute)
	merging := c
	merging.Merging = &until
	if got := merging.MergeOffer(now); got != "" {
		t.Errorf("being merged already, it offers %q", got)
	}
	if got := merging.MergeOffer(until.Add(time.Second)); got != mission.OfferMerge {
		t.Errorf("once that's lapsed, it offers %q", got)
	}
	draft := *c.PR
	draft.IsDraft = true
	c.PR = &draft
	if got := c.MergeOffer(now); got != "" {
		t.Errorf("a draft offers %q", got)
	}
	c.PR = nil
	if got := c.MergeOffer(now); got != "" {
		t.Errorf("no pull request offers %q", got)
	}
}

// A pull request that isn't the mission's isn't merged from its page.
func TestMergeMissionPR_NotAttached(t *testing.T) {
	w, gh := missionMergeFixture(t)
	_, err := w.MergeMissionPR("cache", "frontend#6", MergeNow, AsYou)
	refusedWith(t, err, "not-attached")
	if len(gh.merged) > 0 {
		t.Fatalf("merged %v", gh.merged)
	}
}

// stepMergeFixture is missionMergeFixture with the mission at an Open
// Pull Request step whose pull request is frontend#5, seen ready to
// merge, a GitHub that merges what it's asked to, and an outbox, as the
// daemon has.
func stepMergeFixture(t *testing.T) (*Workspace, *mergeGitHub) {
	t.Helper()
	was := followMergeEvery
	followMergeEvery = time.Millisecond
	t.Cleanup(func() { followMergeEvery = was })
	w, gh := missionMergeFixture(t)
	plan := "## Z\n- Merged.\n## Stops early\n- None.\n## Steps\n1. Open Pull Request\n   - in: `frontend/fix`\n2. Review: what merged.\n"
	if err := w.Missions.WritePlan("cache", plan); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.Missions.SeePR("cache", "frontend/fix", mission.SeenPR{Number: 5, Asked: true, Checks: "success", Review: "APPROVED"}); err != nil {
		t.Fatal(err)
	}
	open := func() []github.PR {
		var out []github.PR
		for _, p := range gh.prs {
			if p.State == "OPEN" {
				out = append(out, *p)
			}
		}
		return out
	}
	gh.OpenPRsFn = func(org, repo string) ([]github.PR, error) { return open(), nil }
	gh.PRsForRepoFn = func(org, repo string) ([]github.PR, error) { return open(), nil }
	gh.MergedPRsForRepoFn = func(org, repo string) ([]github.PR, error) {
		var out []github.PR
		for _, p := range gh.prs {
			if p.State == "MERGED" {
				out = append(out, *p)
			}
		}
		return out, nil
	}
	gh.MergePRFn = func(org, repo string, n int, ask github.MergeAsk) (github.Merging, error) {
		gh.merged = append(gh.merged, fmt.Sprintf("#%d %s %s", n, ask.Head, ask.Method))
		for _, p := range gh.prs {
			if p.Number == n && gh.answer.Status != github.MergeFailed {
				p.State, p.MergedAt = "MERGED", "2026-12-01T10:00:00Z"
			}
		}
		return gh.answer, nil
	}
	q := &outbox.Queue{Root: w.Root()}
	w.opts.Outbox = q
	w.MergeBehind(q)
	q.Resume()
	t.Cleanup(func() { q.Stop(time.Second) })
	return w, gh
}

func leadOf(t *testing.T, w *Workspace) mission.Headline {
	t.Helper()
	d, err := w.Mission("cache")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Headlines) == 0 {
		t.Fatal("no headline")
	}
	return d.Headlines[0]
}

// Merging the pull request of the step a mission's at is the step's: the
// press answers at once, with the step merging and the mission ws's; the
// merge is asked of GitHub behind, and passes the step once it's made.
func TestMergeMissionPR_AtItsStepIsSentBehind(t *testing.T) {
	w, gh := stepMergeFixture(t)
	// GitHub holds its answer till the test has looked at the mission
	// as the press leaves it.
	hold := make(chan struct{})
	merge := gh.MergePRFn
	gh.MergePRFn = func(org, repo string, n int, ask github.MergeAsk) (github.Merging, error) {
		<-hold
		return merge(org, repo, n, ask)
	}
	// As GitHub has answered of merges that went through: asked how one's
	// going, Not Found; the pull request itself says it merged.
	gh.answer = github.Merging{ID: "m1", Status: github.MergePending}
	gh.MergeStatusFn = func(org, repo string, n int, id string) (github.Merging, error) {
		return github.Merging{}, errors.New("could not check the merge of frontend#5: Not Found")
	}
	out, err := w.MergeMissionPR("cache", "frontend#5", MergeNow, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "Merging frontend#5." || len(gh.merged) != 0 {
		t.Fatalf("said %q, merged %v before the press answered", out, gh.merged)
	}
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepMerging || p.Yield.Kind != mission.YieldBusy || p.Text != "frontend#5" || p.By != "you" {
		t.Fatalf("pressed = %+v", p)
	}
	if h := leadOf(t, w); h.Court != mission.CourtAgent || h.Text != "Merging frontend#5" {
		t.Errorf("the mission reads %q, in court %q", h.Text, h.Court)
	}
	// Pressed again meanwhile, it's being merged already.
	_, err = w.MergeMissionPR("cache", "frontend#5", MergeNow, AsYou)
	refusedWith(t, err, "merging")

	close(hold)
	w.opts.Outbox.Wait()
	if !slices.Equal(gh.merged, []string{"#5 h5 squash"}) {
		t.Fatalf("merged %v", gh.merged)
	}
	if st := stepOf(t, w, 1); !st.Accepted() || st.Record.AcceptedBy != "ws" || st.Record.Why != "frontend/fix's pull request merged" {
		t.Errorf("merged: step 1 = %+v", st.Record)
	}
	if left, _ := outbox.In(w.Root(), ""); len(left) != 0 {
		t.Errorf("left in the outbox: %+v", left)
	}
}

// A merge GitHub refuses comes back to the step: it's where it stood,
// with why in the mission's log, and you're told. It isn't kept to send
// again.
func TestMergeMissionPR_AtItsStepNotMerged(t *testing.T) {
	w, gh := stepMergeFixture(t)
	gh.answer = github.Merging{Status: github.MergeFailed, Why: "a required status check is expected"}
	if _, err := w.MergeMissionPR("cache", "frontend#5", MergeNow, AsYou); err != nil {
		t.Fatal(err)
	}
	w.opts.Outbox.Wait()
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepReady || p.Yield.Kind != mission.YieldDo {
		t.Fatalf("not merged = %+v", p)
	}
	if h := leadOf(t, w); h.Court != mission.CourtYou || h.Kind != mission.KindMerge {
		t.Errorf("the mission reads %q (%s), in court %q", h.Text, h.Kind, h.Court)
	}
	events, _ := w.Missions.ReadLog("cache", 0)
	if !slices.ContainsFunc(events, func(e mission.Event) bool {
		return strings.Contains(e.Text, "frontend#5 wasn't merged: GitHub did not merge frontend#5: a required status check is expected")
	}) {
		t.Errorf("the log doesn't say why: %v", events)
	}
	notes, _ := notification.List(w.Root(), notification.Filter{})
	if !slices.ContainsFunc(notes, func(n notification.Notification) bool {
		return n.Kind == notification.MergeFailed && strings.Contains(n.Text, "frontend#5 wasn't merged")
	}) {
		t.Errorf("you weren't told: %+v", notes)
	}
	if left, _ := outbox.In(w.Root(), ""); len(left) != 0 {
		t.Errorf("left in the outbox: %+v", left)
	}
}

// What can be seen to stop it from what ws keeps of the pull request is
// refused as the press is made, not found out behind.
func TestMergeMissionPR_AtItsStepRefusedAtOnce(t *testing.T) {
	w, gh := stepMergeFixture(t)
	gh.prs[0].StatusRollup = "pending"
	w.opts.PRs = NewPRCache()
	w.opts.PRs.Get(w.WS(), gh, []string{"frontend"})
	_, err := w.MergeMissionPR("cache", "frontend#5", MergeNow, AsYou)
	refusedWith(t, err, "not-ready")
	if p := stepOf(t, w, 1).Phase(); p != nil && p.Name == mission.PRStepMerging {
		t.Errorf("refused, and merging: %+v", p)
	}
	if len(gh.merged) != 0 {
		t.Errorf("merged %v", gh.merged)
	}
}

// A merge GitHub does in the background that it then can't be asked
// about is followed by asking the pull request itself, and not for
// ever: the daemon's, behind, stops once it's merged or its time is up.
func TestMergePR_FollowedByThePullRequestItself(t *testing.T) {
	was, wasFor := followMergeEvery, followMergeFor
	followMergeEvery = time.Millisecond
	t.Cleanup(func() { followMergeEvery, followMergeFor = was, wasFor })
	w, gh := mergeFixture(t, readyPR(5, "fix", "main"))
	gh.answer = github.Merging{ID: "m1", Status: github.MergePending}
	asked := 0
	gh.MergeStatusFn = func(org, repo string, n int, id string) (github.Merging, error) {
		if asked++; asked == 3 {
			gh.prs[0].State, gh.prs[0].MergedAt = "MERGED", "2026-12-01T10:00:00Z"
		}
		return github.Merging{}, errors.New("could not check the merge of frontend#5: Not Found")
	}
	out, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != github.MergeMerged || !slices.Equal(gh.deleted, []string{"fix"}) || asked != 3 {
		t.Fatalf("status %q, deleted %v, asked %d times", out.Status, gh.deleted, asked)
	}
	said, _ := os.ReadFile(filepath.Join(w.Root(), ".ws", "exec.log"))
	if n := strings.Count(string(said), "asking how merging frontend#5 goes"); n != 1 {
		t.Errorf("said it couldn't ask %d times, want once", n)
	}

	// One that never merges is left once its time is up.
	w, gh = mergeFixture(t, readyPR(5, "fix", "main"))
	gh.answer = github.Merging{ID: "m1", Status: github.MergePending}
	gh.later = github.Merging{ID: "m1", Status: github.MergePending}
	followMergeFor = 30 * time.Millisecond
	out, err = w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	if err != nil || out.Status != github.MergePending {
		t.Fatalf("never merged: %+v, %v", out, err)
	}
}
