package github

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A merge asked of a branch with a merge queue names no method: the
// queue merges by its own.
func TestMergeAsksNoMethodOfAQueue(t *testing.T) {
	direct := strings.Join(mergeArgs("o", "demo", 7, MergeAsk{Head: "h7", Method: MethodSquash}), " ")
	if !strings.Contains(direct, "merge_method=squash") || !strings.Contains(direct, "sha=h7") || !strings.Contains(direct, "merge_action=default") {
		t.Errorf("direct: %s", direct)
	}
	queued := mergeArgs("o", "demo", 7, MergeAsk{Head: "h7", Method: MethodSquash, Queue: true})
	if slices.ContainsFunc(queued, func(a string) bool { return strings.HasPrefix(a, "merge_method=") }) || !slices.Contains(queued, "sha=h7") {
		t.Errorf("queue: %v", queued)
	}
}

// The Reviews page's list reads what each pull request says of its base's
// merge queue: one in it is open still, with its place.
func TestOpenPRsReadTheMergeQueue(t *testing.T) {
	prs, _, err := parseOpenPRs([]byte(`{"data": {"repository": {"pullRequests": {"pageInfo": {}, "nodes": [
	  {"number": 1, "mergeable": "UNKNOWN", "mergeStateStatus": "UNKNOWN", "isMergeQueueEnabled": true, "isInMergeQueue": true,
	   "mergeQueueEntry": {"position": 2, "state": "AWAITING_CHECKS", "estimatedTimeToMerge": 1530, "enqueuedAt": "2026-12-02T11:54:13Z"}},
	  {"number": 2, "mergeable": "MERGEABLE", "mergeStateStatus": "CLEAN", "isMergeQueueEnabled": true, "isInMergeQueue": false, "mergeQueueEntry": null},
	  {"number": 3, "mergeable": "MERGEABLE", "mergeStateStatus": "CLEAN"}]}}}}`))
	if err != nil || len(prs) != 3 {
		t.Fatalf("%+v %v", prs, err)
	}
	if q := prs[0]; !q.QueueEnabled || !q.Queued || q.Queue == nil || q.Queue.Position != 2 || q.Queue.State != "AWAITING_CHECKS" || q.Queue.EstimatedTimeToMerge != 1530 {
		t.Errorf("queued: %+v %+v", q, q.Queue)
	}
	if p := prs[1]; !p.QueueEnabled || p.Queued || p.Queue != nil {
		t.Errorf("has a queue, not in it: %+v", p)
	}
	if p := prs[2]; p.QueueEnabled || p.Queued {
		t.Errorf("no queue: %+v", p)
	}
}

// A place in the queue reads as one in a line does.
func TestQueuePlace(t *testing.T) {
	for n, want := range map[int]string{0: "", 1: ", next to merge", 3: ", 3rd in line", 11: ", 11th in line", 22: ", 22nd in line"} {
		if got := (&QueueEntry{Position: n}).Place(); got != want {
			t.Errorf("place %d = %q, want %q", n, got, want)
		}
	}
	if got := (*QueueEntry)(nil).Place(); got != "" {
		t.Errorf("in no queue: %q", got)
	}
}

// Why a pull request left the queue is its last removal's reason, and who
// took it out where someone did: the queue's own bot isn't someone.
func TestParseQueueLeft(t *testing.T) {
	read := func(nodes string) QueueExit {
		t.Helper()
		e, err := parseQueueLeft([]byte(`{"data": {"repository": {"pullRequest": {"timelineItems": {"nodes": [` + nodes + `]}}}}}`))
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	if e := read(`{"reason": "failed_checks", "actor": {"__typename": "Bot", "login": "github-merge-queue"}}`); e.Reason != "failed_checks" || e.By != "" || e.Why() != "checks failed in the queue" {
		t.Errorf("failed checks: %+v %q", e, e.Why())
	}
	if e := read(`{"reason": "some_other_reason", "actor": {"__typename": "User", "login": "you"}}`); e.By != "you" || e.Why() != "some other reason" {
		t.Errorf("by hand: %+v %q", e, e.Why())
	}
	if e := read(``); e != (QueueExit{}) || e.Why() != "" {
		t.Errorf("never left: %+v", e)
	}
}

// The fixture adds a pull request whose base has a merge queue to it,
// where it stays, open and reading as GitHub has one read, till it's
// taken out; one set to merge once ready is, whatever the repo's setting.
func TestFixtureMergeQueue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "github.json")
	os.WriteFile(path, []byte(`{"viewer": "you", "repos": {"demo": {
	  "merge": {"methods": ["squash"]},
	  "prs": [{"number": 1, "headRefOid": "h1", "mergeable": "MERGEABLE", "isMergeQueueEnabled": true},
	          {"number": 2, "headRefOid": "h2", "mergeable": "MERGEABLE", "isMergeQueueEnabled": true},
	          {"number": 3, "headRefOid": "h3", "mergeable": "MERGEABLE"}]}}}`), 0o644)
	c := FixtureClient{Path: path}
	m, err := c.MergePR("o", "demo", 1, MergeAsk{Head: "h1", Queue: true})
	if err != nil || m.Status != MergeEnqueued {
		t.Fatalf("%+v %v", m, err)
	}
	pr, _ := c.PRFromNumber("o", "demo", 1)
	if pr.State != "OPEN" || !pr.Queued || pr.Queue == nil || pr.Queue.Position != 1 || pr.Mergeable != "UNKNOWN" || pr.MergeState != "UNKNOWN" {
		t.Fatalf("#1 queued: %+v %+v", pr, pr.Queue)
	}
	// Asked again, it's in the queue already; the next is behind it.
	if m, err := c.MergePR("o", "demo", 1, MergeAsk{}); err != nil || m.Status != MergeEnqueued {
		t.Fatalf("again: %+v %v", m, err)
	}
	if m, err := c.MergeStatus("o", "demo", 1, "x"); err != nil || m.Status != MergeEnqueued {
		t.Fatalf("status: %+v %v", m, err)
	}
	if _, err := c.MergePR("o", "demo", 2, MergeAsk{Head: "h2"}); err != nil {
		t.Fatal(err)
	}
	if pr, _ := c.PRFromNumber("o", "demo", 2); pr.Queue == nil || pr.Queue.Position != 2 {
		t.Fatalf("#2 queued: %+v", pr.Queue)
	}
	if merged, _ := c.MergedPRsForRepo("o", "demo"); len(merged) != 0 {
		t.Fatalf("merged %+v", merged)
	}

	// Taken out, by you: it's as it was, and the one behind moves up.
	if err := c.LeaveQueue("o", "demo", 1); err != nil {
		t.Fatal(err)
	}
	if pr, _ := c.PRFromNumber("o", "demo", 1); pr.Queued || pr.Queue != nil || pr.Mergeable != "MERGEABLE" {
		t.Fatalf("#1 out: %+v", pr)
	}
	if pr, _ := c.PRFromNumber("o", "demo", 2); pr.Queue == nil || pr.Queue.Position != 1 {
		t.Fatalf("#2 moved up: %+v", pr.Queue)
	}
	if e, err := c.QueueLeft("o", "demo", 1); err != nil || e.By != "you" {
		t.Fatalf("left: %+v %v", e, err)
	}
	if err := c.LeaveQueue("o", "demo", 3); err == nil {
		t.Fatal("took out one that isn't in a queue")
	}

	// The repo has auto-merge off: one for a branch with a queue can
	// still be left to join it; one for a branch without can't.
	if err := c.SetAutoMerge("o", "demo", 1, true, MergeAsk{Head: "h1", Queue: true}); err != nil {
		t.Fatalf("merge when ready, with a queue: %v", err)
	}
	if err := c.SetAutoMerge("o", "demo", 3, true, MergeAsk{Head: "h3"}); err == nil {
		t.Fatal("auto-merge set where the repo has it off and there's no queue")
	}
}
