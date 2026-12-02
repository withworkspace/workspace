package ops

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/config"
	"github.com/withworkspace/workspace/internal/github"
	"github.com/withworkspace/workspace/internal/mission"
	"github.com/withworkspace/workspace/internal/notification"
	"github.com/withworkspace/workspace/internal/pulls"
)

// queueFixture is mergeFixture where main has a merge queue: GitHub adds
// what it's asked to merge to it (the pull request is open still, and
// reads as one in a queue does), remembers whether a method was asked
// for, and takes out what it's asked to.
func queueFixture(t *testing.T, prs ...*github.PR) (*Workspace, *mergeGitHub, *[]string) {
	t.Helper()
	for _, p := range prs {
		p.QueueEnabled = true
	}
	w, gh := mergeFixture(t, prs...)
	gh.answer = github.Merging{ID: "m1", Status: github.MergeEnqueued}
	var asked []string
	gh.MergePRFn = func(org, repo string, n int, ask github.MergeAsk) (github.Merging, error) {
		asked = append(asked, strings.TrimSpace(strings.Join([]string{"#" + strings.TrimPrefix(ask.Head, "h"), ask.Method, map[bool]string{true: "queue"}[ask.Queue]}, " ")))
		if gh.answer.Status == github.MergeEnqueued {
			enqueue(gh, n)
		}
		return gh.answer, nil
	}
	gh.LeaveQueueFn = func(org, repo string, n int) error {
		for _, p := range gh.prs {
			if p.Number == n {
				p.Queued, p.Queue, p.Mergeable, p.MergeState = false, nil, "MERGEABLE", "CLEAN"
			}
		}
		asked = append(asked, "leave")
		return nil
	}
	return w, gh, &asked
}

func enqueue(gh *mergeGitHub, n int) {
	for _, p := range gh.prs {
		if p.Number == n {
			p.Queued, p.Queue, p.Mergeable, p.MergeState = true, &github.QueueEntry{Position: 2, State: "AWAITING_CHECKS"}, "UNKNOWN", "UNKNOWN"
		}
	}
}

// Merging a pull request whose base has a merge queue adds it to the
// queue: no method's asked for (the queue has its own, whatever ws.toml
// says of the repo's), it's said to be queued, not merged, and its branch
// stays, which is said.
func TestMergePR_QueueAddsIt(t *testing.T) {
	w, gh, asked := queueFixture(t, readyPR(5, "fix", "main"))
	w.Config().Repos = map[string]config.RepoConfig{"frontend": {Merge: "rebase"}} // not one the repo allows
	out, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*asked, []string{"#5  queue"}) || len(gh.deleted) != 0 {
		t.Fatalf("asked %q, deleted %v", *asked, gh.deleted)
	}
	if out.Status != github.MergeEnqueued || !out.Queue || out.Method != "" {
		t.Fatalf("%+v", out)
	}
	if got := out.String(); got != "Added frontend#5 to the merge queue. Branch fix is not deleted once the queue merges it." {
		t.Errorf("said %q", got)
	}

	// In the queue, it isn't asked for again: it's merging, in its turn.
	_, err = w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	refusedWith(t, err, "queued")
	if !strings.Contains(err.Error(), "frontend#5 is in the merge queue already, 2nd in line") {
		t.Errorf("refused with %q", err)
	}
	_, err = w.MergePR("frontend", 5, MergeAsk{When: MergeReady}, AsYou)
	refusedWith(t, err, "queued")
	if len(*asked) != 1 {
		t.Fatalf("asked %q", *asked)
	}

	// Off takes it out.
	out, err = w.MergePR("frontend", 5, MergeAsk{When: MergeOff}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != MergeLeft || out.String() != "Removed frontend#5 from the merge queue." || (*asked)[len(*asked)-1] != "leave" {
		t.Fatalf("left: %+v, said %q, asked %q", out, out, *asked)
	}
	_, err = w.MergePR("frontend", 5, MergeAsk{When: MergeOff}, AsYou)
	refusedWith(t, err, "not-set")
}

// The repo deleting merged branches itself, there's nothing to say of
// the branch.
func TestMergePR_QueueWhereTheRepoDeletesBranches(t *testing.T) {
	w, gh, _ := queueFixture(t, readyPR(5, "fix", "main"))
	gh.settings.DeleteBranch = true
	out, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "Added frontend#5 to the merge queue." {
		t.Errorf("said %q", got)
	}
}

// One only waiting, for a branch with a merge queue, can be left to join
// it once it's ready though the repo has auto-merge off: GitHub takes
// that of such a branch whatever the setting. Without a queue it's
// refused.
func TestMergePR_QueueWhenReady(t *testing.T) {
	waiting := readyPR(6, "other", "main")
	waiting.StatusRollup = "pending"
	w, gh, _ := queueFixture(t, waiting)
	gh.settings.AutoMerge = false
	out, err := w.MergePR("frontend", 6, MergeAsk{When: MergeReady}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != "on" || !slices.Equal(gh.auto, []string{"#6 true h6"}) || out.String() != "frontend#6 joins the merge queue once it is ready." {
		t.Fatalf("%+v, auto %v, said %q", out, gh.auto, out)
	}

	plain := readyPR(7, "third", "main")
	plain.StatusRollup = "pending"
	w, gh = mergeFixture(t, plain)
	gh.settings.AutoMerge = false
	_, err = w.MergePR("frontend", 7, MergeAsk{When: MergeReady}, AsYou)
	refusedWith(t, err, "no-auto-merge")
}

// A merge GitHub takes in the background and then adds to the queue is
// followed till it says so, and no longer: it's the queue's from there.
func TestMergePR_QueuePendingFollowed(t *testing.T) {
	was := followMergeEvery
	followMergeEvery = time.Millisecond
	t.Cleanup(func() { followMergeEvery = was })
	w, gh, _ := queueFixture(t, readyPR(5, "fix", "main"))
	gh.answer = github.Merging{ID: "m1", Status: github.MergePending}
	gh.later = github.Merging{ID: "m1", Status: github.MergeEnqueued}
	out, err := w.MergePR("frontend", 5, MergeAsk{}, AsYou)
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != github.MergeEnqueued || len(gh.deleted) != 0 || !strings.HasPrefix(out.String(), "Added frontend#5 to the merge queue.") {
		t.Fatalf("status %q, deleted %v, said %q", out.Status, gh.deleted, out)
	}
}

// Merged at its step, a pull request whose base has a merge queue is
// added to it: the step isn't passed, and isn't yours either. It waits on
// the queue, the mission says where it is, and its card takes it out.
// Once the queue merges it, the step's passed as by any merge.
func TestMergeMissionPR_AtItsStepJoinsTheQueue(t *testing.T) {
	w, gh := stepMergeFixture(t)
	for _, p := range gh.prs {
		p.QueueEnabled = true
	}
	gh.answer = github.Merging{ID: "m1", Status: github.MergeEnqueued}
	gh.MergePRFn = func(org, repo string, n int, ask github.MergeAsk) (github.Merging, error) {
		gh.merged = append(gh.merged, "#5")
		enqueue(gh, n)
		return gh.answer, nil
	}
	if _, err := w.MergeMissionPR("cache", "frontend#5", MergeNow, AsYou); err != nil {
		t.Fatal(err)
	}
	w.opts.Outbox.Wait()
	if len(gh.merged) != 1 {
		t.Fatalf("asked %v", gh.merged)
	}
	if st := stepOf(t, w, 1); st.Accepted() {
		t.Fatalf("queued, not merged: step 1 passed: %+v", st.Record)
	}
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepOpen || p.Yield.Kind != mission.YieldOutside {
		t.Fatalf("queued: step 1 = %+v", p)
	}
	h := leadOf(t, w)
	if h.Text != "frontend#5 is in the merge queue, 2nd in line · nothing for you to do" || h.Action.AutoMerge != "queued" {
		t.Errorf("the mission reads %q, action %+v", h.Text, h.Action)
	}
	m, _ := w.Missions.Load("cache")
	if seen := seenOf(m, "frontend/fix"); seen == nil || !seen.Queued {
		t.Errorf("seen: %+v", seen)
	}
	// Pressed again, from a page that hasn't caught up: it's there already.
	_, err := w.MergeMissionPR("cache", "frontend#5", MergeNow, AsYou)
	refusedWith(t, err, "queued")

	// The queue merges it.
	for _, p := range gh.prs {
		if p.Number == 5 {
			p.State, p.MergedAt, p.Queued, p.Queue = "MERGED", "2026-12-01T10:00:00Z", false, nil
		}
	}
	w.seeAgain("cache")
	if st := stepOf(t, w, 1); !st.Accepted() || st.Record.Why != "frontend/fix's pull request merged" {
		t.Errorf("merged by the queue: step 1 = %+v", st.Record)
	}
}

// A pull request of yours the queue put out, still open, is news: you're
// told, with GitHub's reason. One you took out yourself isn't.
func TestQueueLeftIsToldToYou(t *testing.T) {
	w, gh := mergeFixture(t)
	list := func(queued ...int) *pulls.List {
		l := &pulls.List{Me: "you", Sections: []pulls.Section{{}}}
		for _, n := range []int{5, 6, 7} {
			pr := pulls.PR{Repo: "frontend", Number: n, Mine: n != 7, Queued: slices.Contains(queued, n)}
			l.Sections[0].Rows = append(l.Sections[0].Rows, pulls.Row{PR: &pr})
		}
		return l
	}
	gh.QueueLeftFn = func(org, repo string, n int) (github.QueueExit, error) {
		if n == 6 {
			return github.QueueExit{By: "You"}, nil
		}
		return github.QueueExit{Reason: "failed_checks"}, nil
	}
	w.queueLeft(list(5, 6, 7), list())
	var told []string
	all, _ := notification.List(w.Root(), notification.Filter{})
	for _, n := range all {
		if n.Kind == notification.MergeFailed {
			told = append(told, n.Text)
		}
	}
	if !slices.Equal(told, []string{"frontend#5 left the merge queue without merging: checks failed in the queue"}) {
		t.Fatalf("told %q", told)
	}
	// Still in it, or never in it: nothing.
	w.queueLeft(list(5), list(5))
	w.queueLeft(list(), list())
	if again, _ := notification.List(w.Root(), notification.Filter{}); len(again) != len(all) {
		t.Errorf("told again: %+v", again)
	}
}
