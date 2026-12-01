package ops

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/github"
	"github.com/withworkspace/workspace/internal/mission"
	"github.com/withworkspace/workspace/internal/outbox"
)

// prPlan is a draft pull request opened at step 1, then the user's
// review of what merged.
const prPlan = "## Z\n- Merged.\n## Stops early\n- None.\n## Steps\n" +
	"1. Open Pull Request\n   - in: `frontend/one`\n   - draft: yes\n" +
	"2. Review: what merged.\n"

// prFixture is the cache mission at its Open Pull Request step, frontend#5
// open from frontend/one as a draft, its checks pending, on a GitHub that
// remembers what's marked ready and posted, and has said what said says.
type prGitHub struct {
	github.Stub
	readied []int
	posted  []string
	said    []github.Said
	threads []github.ReviewThread
}

func prFixture(t *testing.T) (*Workspace, *[]string, *prGitHub) {
	t.Helper()
	w, runs := fixture(t, "", "one")
	gh := &prGitHub{}
	gh.MarkReadyFn = func(org, repo string, n int) error { gh.readied = append(gh.readied, n); return nil }
	gh.CommentFn = func(org, repo string, n int, body string) error { gh.posted = append(gh.posted, body); return nil }
	gh.ReplyToThreadFn = func(org, repo string, n int, id, body string) error {
		gh.posted = append(gh.posted, id+": "+body)
		return nil
	}
	gh.DiscussionFn = func(string, string, int) ([]github.Said, error) { return gh.said, nil }
	gh.ReviewThreadsFn = func(string, string, int) ([]github.ReviewThread, error) { return gh.threads, nil }
	w.opts.GitHub = gh
	if err := w.Missions.WritePlan("cache", prPlan); err != nil {
		t.Fatal(err)
	}
	w.Missions.SeePR("cache", "frontend/one", mission.SeenPR{Number: 5, Draft: true, Checks: "pending"})
	return w, runs, gh
}

// watchPR has the watch see frontend#5 as pr says.
func watchPR(t *testing.T, w *Workspace, pr github.PR) {
	t.Helper()
	m, err := w.Missions.Load("cache")
	if err != nil {
		t.Fatal(err)
	}
	pr.Number = 5
	w.WatchPRs([]MissionView{{M: m, State: mission.Review, Capsules: []CapsuleView{{Capsule: m.Capsules[0], Exists: true, PR: &pr, PRS: mission.PROpen}}}})
}

func prLog(t *testing.T, w *Workspace) []string {
	t.Helper()
	events, _ := w.Missions.ReadLog("cache", 0)
	var out []string
	for _, e := range events {
		if e.Kind == mission.EventPR {
			out = append(out, e.What+": "+e.Text)
		}
	}
	return out
}

// Red checks at the step come round to the orchestrator, by the process,
// until max_rounds; then they're yours.
func TestPRStep_RedChecksComeRound(t *testing.T) {
	w, runs, _ := prFixture(t)
	w.cur.cfg.Missions.MaxRounds = 1
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "failure"})
	if len(*runs) != 1 || (*runs)[0] != "cache/pr" || !strings.Contains(strings.Join(prLog(t, w), "|"), "checks-failed: frontend#5: checks failing") {
		t.Fatalf("round 1: runs %v, log %v", *runs, prLog(t, w))
	}
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending"})
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "failure", Mergeable: "CONFLICTING"})
	m, _ := w.Missions.Load("cache")
	if q, ok := m.Question(); !ok || !strings.Contains(q.Text, "frontend#5 has merge conflicts again: round 2") || len(*runs) != 1 {
		t.Errorf("round 2: question %+v, runs %v", q, *runs)
	}
	if st := stepRecord(t, w, 1); st.Record.Rounds != 2 {
		t.Errorf("rounds = %d", st.Record.Rounds)
	}
}

// While GitHub is working out whether a pull request merges (it does
// after its base moves), one seen to conflict still does: it's not news a
// second time when GitHub says so again. One not seen to is unknown.
func TestPRStep_ConflictWhileGitHubWorksItOut(t *testing.T) {
	w, _, _ := prFixture(t)
	conflicts := func() (n int) {
		for _, l := range prLog(t, w) {
			if strings.HasPrefix(l, mission.PREventConflict+": ") {
				n++
			}
		}
		return n
	}
	watchPR(t, w, github.PR{StatusRollup: "success", Mergeable: "UNKNOWN"})
	if conflicts() != 0 {
		t.Fatalf("unknown, not seen to conflict: %v", prLog(t, w))
	}
	watchPR(t, w, github.PR{StatusRollup: "success", Mergeable: "CONFLICTING"})
	watchPR(t, w, github.PR{StatusRollup: "success", Mergeable: "UNKNOWN"})
	watchPR(t, w, github.PR{StatusRollup: "success", Mergeable: "CONFLICTING"})
	if conflicts() != 1 {
		t.Errorf("a conflict, unknown, a conflict: said %d times: %v", conflicts(), prLog(t, w))
	}
	m, _ := w.Missions.Load("cache")
	seen := m.Capsules[0].SeenPR
	for _, c := range []struct {
		mergeable         string
		seen              *mission.SeenPR
		conflict, unknown bool
	}{
		{"MERGEABLE", seen, false, false},
		{"", seen, false, false},
		{"CONFLICTING", nil, true, false},
		{"UNKNOWN", seen, true, false},
		{"UNKNOWN", nil, false, true},
		{"UNKNOWN", &mission.SeenPR{Number: 5}, false, true},
		{"UNKNOWN", &mission.SeenPR{Number: 4, Conflict: true}, false, true}, // another pull request's
	} {
		if conflict, unknown := merges(&github.PR{Number: 5, Mergeable: c.mergeable}, c.seen); conflict != c.conflict || unknown != c.unknown {
			t.Errorf("merges(%q, %+v) = %v, %v", c.mergeable, c.seen, conflict, unknown)
		}
	}
}

// A draft whose checks pass is the orchestrator's to mark ready, by the
// process; with the orchestrator off, yours to go on from, which marks it
// ready; and where ws holds review_before_ready, your review's.
func TestPRStep_GreenDraft(t *testing.T) {
	w, runs, gh := prFixture(t)
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "success"})
	if len(*runs) != 1 || len(gh.readied) != 0 {
		t.Fatalf("green, the orchestrator on: runs %v, readied %v", *runs, gh.readied)
	}
	_, err := w.MarkReady("cache", "", AsCrew("c1"))
	refusedWith(t, err, "not-yours")
	if said, err := w.MarkReady("cache", "", AsOrchestrator); err != nil || !strings.Contains(said, "marked frontend#5 ready for review") || len(gh.readied) != 1 {
		t.Errorf("marked ready: %q, %v, %v", said, err, gh.readied)
	}
	_, err = w.MarkReady("cache", "", AsOrchestrator)
	refusedWith(t, err, "not-draft")

	// Off: the user's asked, and going on marks it ready.
	w2, _, gh2 := prFixture(t)
	off := false
	w2.cur.cfg.Orchestrator.Enabled = &off
	watchPR(t, w2, github.PR{IsDraft: true, StatusRollup: "success"})
	m, _ := w2.Missions.Load("cache")
	task := m.Asking()
	if task == nil || task.Step != 1 || task.Verb != mission.TaskApprove || !strings.Contains(task.Text, "go on to mark it ready") {
		t.Fatalf("the task = %+v", task)
	}
	if a, err := w2.AnswerTask("cache", task.N, AsYou, mission.CheckInGoOn); err != nil || !strings.Contains(a.Next, "marked frontend#5 ready") || len(gh2.readied) != 1 {
		t.Errorf("going on: %+v, %v, %v", a, err, gh2.readied)
	}
	if m, _ = w2.Missions.Load("cache"); len(m.Tasks) != 0 {
		t.Errorf("tasks left: %+v", m.Tasks)
	}

	// Held: your review first; the orchestrator can't mark it ready.
	w3, runs3, gh3 := prFixture(t)
	held := true
	w3.cur.cfg.Missions.ReviewBeforeReady = &held
	watchPR(t, w3, github.PR{IsDraft: true, StatusRollup: "success"})
	m, _ = w3.Missions.Load("cache")
	if task := m.Asking(); task == nil || !strings.Contains(task.Text, "With missions.review_before_ready on, approve frontend/one in review") || len(*runs3) != 0 {
		t.Errorf("held: task %+v, runs %v", task, *runs3)
	}
	_, err = w3.MarkReady("cache", "", AsOrchestrator)
	refusedWith(t, err, "guarantee")
	if len(gh3.readied) != 0 {
		t.Errorf("marked ready past the guarantee: %v", gh3.readied)
	}
}

// What people say on the PR at its step is news, once: the orchestrator's
// to act on by the process, what you said yourself not.
func TestPRStep_WhatsSaid(t *testing.T) {
	w, runs, gh := prFixture(t)
	gh.said = []github.Said{{ID: "C1", Author: "alice", Body: "Early thoughts", At: "2026-11-15T09:00:00Z"}}
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending"}) // where reading starts
	if len(*runs) != 0 || len(prLog(t, w)) != 0 {
		t.Fatalf("what was said before is news: %v, %v", *runs, prLog(t, w))
	}
	gh.said = append(gh.said, github.Said{ID: "C2", Author: "you", Body: "Thanks!", At: "2026-11-15T10:00:00Z"},
		github.Said{ID: "R1", Author: "bob", State: "CHANGES_REQUESTED", Body: "Key it per tenant.", At: "2026-11-15T10:05:00Z"})
	gh.threads = []github.ReviewThread{{ID: "PRRT_1", Path: "cache.go", Line: 12, Comments: []github.ThreadComment{{Author: "bob", Body: "Why a map?", At: "2026-11-15T10:06:00Z"}}}}
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending", ReviewDecision: "CHANGES_REQUESTED"})
	got := strings.Join(prLog(t, w), "|")
	for _, want := range []string{"said: bob reviewed frontend#5 (changes requested): Key it per tenant.", "said: bob on frontend#5, `cache.go:12` (thread PRRT_1): Why a map?", "changes-requested: frontend#5: changes requested"} {
		if !strings.Contains(got, want) {
			t.Errorf("the log lacks %q: %s", want, got)
		}
	}
	if strings.Contains(got, "Thanks!") || strings.Contains(got, "Early thoughts") || len(*runs) != 1 {
		t.Errorf("news: %s, runs %v", got, *runs)
	}
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending", ReviewDecision: "CHANGES_REQUESTED"})
	if len(*runs) != 1 {
		t.Errorf("said twice: runs %v", *runs)
	}
}

// Crew draft replies: to a person, it waits for you, and you post it or
// not; to a bot, it's posted at once. The orchestrator doesn't draft them.
func TestPRStep_Replies(t *testing.T) {
	w, _, gh := prFixture(t)
	gh.threads = []github.ReviewThread{{ID: "PRRT_1", Path: "cache.go", Comments: []github.ThreadComment{{Author: "bob", Body: "Why a map?", At: "2026-11-15T10:06:00Z"}}}}
	gh.said = []github.Said{{ID: "C9", Author: "codecov", Bot: true, Body: "Coverage down 2%", At: "2026-11-15T10:00:00Z"}}

	_, err := w.DraftReply("cache", "frontend#5", "PRRT_1", "", "A map's enough here.", AsOrchestrator)
	refusedWith(t, err, "not-yours")
	_, err = w.DraftReply("cache", "frontend#9", "", "bob", "Hi", AsCrew("c1"))
	refusedWith(t, err, "not-the-missions")

	r, err := w.DraftReply("cache", "frontend#5", "PRRT_1", "", "A map's enough: lookups are by key.", AsCrew("c1"))
	if err != nil || r.Posted || r.Reply.To != "bob" || len(gh.posted) != 0 {
		t.Fatalf("to a person: %+v, %v, posted %v", r, err, gh.posted)
	}
	m, _ := w.Missions.Load("cache")
	task := m.Asking()
	if task == nil || task.Verb != mission.TaskReply || task.Reply != 1 || !strings.Contains(task.Text, "c1 drafted a reply on thread PRRT_1 on frontend#5, to bob: “A map's enough") || strings.Join(task.Options, "|") != "Post it|Don't post" {
		t.Fatalf("the task = %+v", task)
	}
	if a, err := w.AnswerTask("cache", task.N, AsYou, mission.ReplyPost); err != nil || a.Next != "posted on thread PRRT_1 on frontend#5" || strings.Join(gh.posted, "|") != "PRRT_1: A map's enough: lookups are by key." {
		t.Errorf("posting it: %+v, %v, %v", a, err, gh.posted)
	}
	if m, _ = w.Missions.Load("cache"); m.Replies[0].Posted == nil || len(m.Tasks) != 0 {
		t.Errorf("after posting: %+v, tasks %+v", m.Replies[0], m.Tasks)
	}

	// Another, not posted.
	w.DraftReply("cache", "frontend#5", "", "bob", "Thanks for looking.", AsCrew("c1"))
	m, _ = w.Missions.Load("cache")
	w.AnswerTask("cache", m.Asking().N, AsYou, mission.ReplyDont)
	if m, _ = w.Missions.Load("cache"); !m.Replies[1].Dropped || len(gh.posted) != 1 {
		t.Errorf("not posted: %+v, %v", m.Replies[1], gh.posted)
	}

	// To a bot: posted at once.
	if r, err := w.DraftReply("cache", "frontend#5", "", "codecov", "Covered by the new tests.", AsCrew("c1")); err != nil || !r.Posted || gh.posted[1] != "@codecov Covered by the new tests." {
		t.Errorf("to a bot: %+v, %v, %v", r, err, gh.posted)
	}
	// replies_need_me off: posted at once.
	off := false
	w.cur.cfg.Missions.RepliesNeedMe = &off
	if r, err := w.DraftReply("cache", "frontend#5", "", "bob", "Done.", AsCrew("c1")); err != nil || !r.Posted {
		t.Errorf("not held: %+v, %v", r, err)
	}
}

// Closed without merging is the orchestrator's call; with it off, yours.
func TestPRStep_Closed(t *testing.T) {
	w, runs, gh := prFixture(t)
	gh.PRFromNumberFn = func(org, repo string, n int) (*github.PR, error) {
		return &github.PR{Number: n, State: "CLOSED"}, nil
	}
	m, _ := w.Missions.Load("cache")
	w.WatchPRs([]MissionView{{M: m, State: mission.Review, Capsules: []CapsuleView{{Capsule: m.Capsules[0], Exists: true}}}})
	if got := strings.Join(prLog(t, w), "|"); got != "closed: frontend#5 closed without merging" || len(*runs) != 1 {
		t.Errorf("closed: log %q, runs %v", got, *runs)
	}
}

// The first thing anyone says on a PR nobody had said anything on is news.
func TestPRStep_FirstThingSaid(t *testing.T) {
	w, runs, gh := prFixture(t)
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending"})
	gh.said = []github.Said{{ID: "C1", Author: "alice", Body: "Looks good so far", At: "2026-11-15T09:00:00Z"}}
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending"})
	if got := strings.Join(prLog(t, w), "|"); got != "said: alice commented on frontend#5: Looks good so far" || len(*runs) != 1 {
		t.Errorf("the first comment: %q, runs %v", got, *runs)
	}
}

// Merged, the step passes, and what ws asked about the pull request while
// it was open is moot.
func TestPRStep_MergedTakesBackItsQuestion(t *testing.T) {
	w, _, _ := prFixture(t)
	off := false
	w.cur.cfg.Orchestrator.Enabled = &off
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "failure"})
	if m, _ := w.Missions.Load("cache"); m.Asking() == nil || !strings.Contains(m.Asking().Text, "frontend#5: checks failing. The orchestrator is off") {
		t.Fatalf("asked: %+v", m.Asking())
	}
	m, _ := w.Missions.Load("cache")
	pr := github.PR{Number: 5}
	w.WatchPRs([]MissionView{{M: m, State: mission.Review, Capsules: []CapsuleView{{Capsule: m.Capsules[0], Exists: true, PR: &pr, PRS: mission.PRMerged}}}})
	m, _ = w.Missions.Load("cache")
	if st := stepRecord(t, w, 1); !st.Accepted() || len(m.Tasks) != 1 || m.Tasks[0].Step != 2 {
		t.Errorf("after the merge: step 1 %+v, tasks %+v", st.Record, m.Tasks)
	}
}

// So is what the orchestrator asked at the step (whether to merge it):
// left open, it would be what the mission waits on you for, and hold an
// ending that's otherwise ws's to make. What it asked before the mission
// reached the step, and what crew asked, stay yours to answer.
func TestPRStep_MergedSettlesWhatTheOrchestratorAskedAtIt(t *testing.T) {
	// merged is the mission's open questions once frontend#5 has merged
	// at step 2, the orchestrator having asked what it asked when.
	merged := func(t *testing.T, asked string, when time.Time) (left, notes []string) {
		t.Helper()
		w, _, _ := prFixture(t)
		if err := w.Missions.WritePlan("cache", "## Z\n- Merged.\n## Stops early\n- None.\n## Steps\n1. Work: Build it.\n   - in: `frontend/one`\n2. Open Pull Request\n   - in: `frontend/one`\n3. Review: what merged.\n"); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Flag("cache", "The brief names two caches: both, or the token cache alone?", AsCrew("c1"), "Both", "The token cache"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := w.Missions.AcceptStage("cache", "you", "built"); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Missions.OpenTask("cache", mission.Task{Verb: mission.TaskAnswer, Text: asked, By: AsOrchestrator.By(), At: when}); err != nil {
			t.Fatal(err)
		}
		m, _ := w.Missions.Load("cache")
		pr := github.PR{Number: 5}
		w.WatchPRs([]MissionView{{M: m, State: mission.Review, Capsules: []CapsuleView{{Capsule: m.Capsules[0], Exists: true, PR: &pr, PRS: mission.PRMerged}}}})
		if st := stepRecord(t, w, 2); !st.Accepted() {
			t.Fatalf("step 2 = %+v", st.Record)
		}
		m, _ = w.Missions.Load("cache")
		for _, task := range m.Tasks {
			if task.Step == 0 {
				left = append(left, task.By+": "+task.Text)
			}
		}
		events, _ := w.Missions.ReadLog("cache", 0)
		for _, e := range events {
			if e.Kind == mission.EventNote {
				notes = append(notes, e.Text)
			}
		}
		return left, notes
	}

	left, notes := merged(t, "frontend#5 is green and mergeable: do you want to merge it?", time.Now().UTC().Add(time.Minute))
	if len(left) != 1 || !strings.HasPrefix(left[0], "c1: The brief names two caches") {
		t.Errorf("asked at the step: still asked %q", left)
	}
	if got := strings.Join(notes, "|"); !strings.Contains(got, "closed: step 2 passed, pull request merged: orchestrator's question settled") {
		t.Errorf("the log doesn't say why it closed: %s", got)
	}

	left, _ = merged(t, "The cache's size isn't in the brief: 1,000 entries, or unbounded?", time.Now().UTC().Add(-time.Hour))
	if len(left) != 2 || !strings.HasPrefix(left[1], "orchestrator: The cache's size isn't in the brief") {
		t.Errorf("asked before the step: still asked %q", left)
	}
}

// A bot's comment on the pull request itself (a coverage summary) is
// logged, and brings nobody round: its review, or its comment on a line,
// does, as a person's would.
func TestPRStep_ABotsSummaryWakesNobody(t *testing.T) {
	w, runs, gh := prFixture(t)
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending"})
	gh.said = []github.Said{{ID: "C1", Author: "github-actions", Bot: true, Body: "# Summary: line coverage 64.5%", At: "2026-11-15T09:00:00Z"}}
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending"})
	if got := strings.Join(prLog(t, w), "|"); got != "said: github-actions commented on frontend#5: # Summary: line coverage 64.5%" || len(*runs) != 0 {
		t.Fatalf("a bot's summary: log %q, runs %v", got, *runs)
	}
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending"})
	if len(prLog(t, w)) != 1 {
		t.Errorf("logged twice: %v", prLog(t, w))
	}
	gh.said = append(gh.said, github.Said{ID: "R1", Author: "review-bot", Bot: true, State: "COMMENTED", Body: "Two things to look at.", At: "2026-11-15T09:05:00Z"})
	watchPR(t, w, github.PR{IsDraft: true, StatusRollup: "pending"})
	if len(*runs) != 1 || (*runs)[0] != "cache/pr" {
		t.Errorf("a bot's review: runs %v, log %v", *runs, prLog(t, w))
	}
}

// A merge ws sees after the pull request's step was passed (the
// orchestrator accepted it, told of the merge) is no news to anyone.
func TestPRStep_AMergeAfterItsStepPassedWakesNobody(t *testing.T) {
	w, runs, _ := prFixture(t)
	if _, _, err := w.Missions.AcceptStage("cache", "orchestrator", "frontend#5 merged, as the user said"); err != nil {
		t.Fatal(err)
	}
	m, _ := w.Missions.Load("cache")
	pr := github.PR{Number: 5}
	w.WatchPRs([]MissionView{{M: m, State: mission.Review, Capsules: []CapsuleView{{Capsule: m.Capsules[0], Exists: true, PR: &pr, PRS: mission.PRMerged}}}})
	if got := strings.Join(prLog(t, w), "|"); got != "merged: frontend#5 merged" || len(*runs) != 0 {
		t.Errorf("a merge after its step: log %q, orchestrator ran %v", got, *runs)
	}
}

// A merge that passes the plan's last step brings the mission to Z: the
// orchestrator is woken to suggest how it ends. One that leaves a step to
// go doesn't wake it.
func TestPRStep_MergeAtTheLastStepWakesTheOrchestrator(t *testing.T) {
	merge := func(w *Workspace) {
		m, _ := w.Missions.Load("cache")
		pr := github.PR{Number: 5}
		w.WatchPRs([]MissionView{{M: m, State: mission.Review, Capsules: []CapsuleView{{Capsule: m.Capsules[0], Exists: true, PR: &pr, PRS: mission.PRMerged}}}})
	}
	w, runs, _ := prFixture(t)
	merge(w)
	if st := stepRecord(t, w, 1); !st.Accepted() || len(*runs) != 0 {
		t.Errorf("a step to go: step 1 %+v, orchestrator ran %v", st.Record, *runs)
	}

	w, runs, _ = prFixture(t)
	if err := w.Missions.WritePlan("cache", "## Z\n- Merged.\n## Stops early\n- None.\n## Steps\n1. Open Pull Request\n   - in: `frontend/one`\n"); err != nil {
		t.Fatal(err)
	}
	merge(w)
	if st := stepRecord(t, w, 1); !st.Accepted() || len(*runs) != 1 || (*runs)[0] != "cache/pr" {
		t.Errorf("the last step: step 1 %+v, orchestrator ran %v", st.Record, *runs)
	}
}

// headlineWith is the cache mission's headline, as a page has it, with
// GitHub's lists as prs.
func headlineWith(t *testing.T, w *Workspace, prs PRIndex) mission.Headline {
	t.Helper()
	m, err := w.Missions.Load("cache")
	if err != nil {
		t.Fatal(err)
	}
	v := BuildMissionViewsFrom(w.WS(), prs, []*mission.Mission{m})[0]
	events, _ := w.Missions.ReadLog("cache", 0)
	return mission.Resolve(MissionSnapshot(v, "", events, nil, mission.DocThreads{}, false))[0]
}

// A pull request ws has seen open, which GitHub's lists as ws has them
// don't have yet (ws has only just opened it, or its daemon's only just
// started), is said as it was last seen: the mission waits on it, and
// isn't one nobody's on. Nothing known of how it stands, it's ws's to ask,
// not ready to merge. What GitHub says, once it has, is what's said; and
// one seen closed isn't said to be open.
func TestPRStep_SeenBeforeGitHubIsAsked(t *testing.T) {
	w, _, _ := prFixture(t)
	if h := headlineWith(t, w, PRIndex{}); h.Kind != mission.KindChecksRunning || !strings.Contains(h.Text, "frontend#5's checks are running") {
		t.Errorf("last seen with its checks pending: %+v", h)
	}

	w.Missions.SeePR("cache", "frontend/one", mission.SeenPR{Number: 5})
	h := headlineWith(t, w, PRIndex{})
	if h.Court != mission.CourtAgent || h.Kind != mission.KindMovingOn || h.Text != "frontend#5 is open: asking GitHub for checks and review status" {
		t.Errorf("only just opened: %+v", h)
	}

	open := PRIndex{"frontend": repoPRs{open: map[string]*github.PR{"one": {Number: 5, HeadRefName: "one", ReviewDecision: "REVIEW_REQUIRED"}}}}
	if h := headlineWith(t, w, open); h.Kind != mission.KindAwaitingReview {
		t.Errorf("as GitHub has it: %+v", h)
	}

	w.Missions.SeePR("cache", "frontend/one", mission.SeenPR{Number: 5, Closed: true})
	if h := headlineWith(t, w, PRIndex{}); h.Kind == mission.KindMovingOn || h.Kind == mission.KindChecksRunning || strings.Contains(h.Text, "frontend#5") {
		t.Errorf("seen closed: %+v", h)
	}
}

// A mission at its Open Pull Request step, waiting on GitHub, is one the
// daemon looks at sooner than the rest: not one whose pull request is
// yours, nor one parked, nor one elsewhere on its plan.
func TestWaitsOnGitHub(t *testing.T) {
	w, _, _ := prFixture(t)
	at := func() bool { return WaitsOnGitHub(mustLoad(t, w, "cache")) }
	watchPR(t, w, github.PR{State: "OPEN", StatusRollup: "failure"})
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepRed || at() {
		t.Fatalf("checks failing: %+v, waits on GitHub %v", p, at())
	}
	watchPR(t, w, github.PR{State: "OPEN", StatusRollup: "pending"})
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepOpen || !at() {
		t.Fatalf("checks running: %+v, waits on GitHub %v", p, at())
	}
	if _, err := w.Missions.Update("cache", func(m *mission.Mission) error { m.State = mission.Parked; return nil }); err != nil {
		t.Fatal(err)
	}
	if at() {
		t.Errorf("parked: it waits on GitHub")
	}
}

// In the daemon, a reply you say to post is kept as posted, and its
// question closed, as you answer; GitHub is told behind. One GitHub
// won't take is a draft again, asked of you again with why.
func TestPRStep_RepliesArePostedBehind(t *testing.T) {
	w, _, gh := prFixture(t)
	gh.threads = []github.ReviewThread{{ID: "PRRT_1", Path: "cache.go", Comments: []github.ThreadComment{{Author: "bob", Body: "Why a map?", At: "2026-11-15T10:06:00Z"}}}}
	q := &outbox.Queue{Root: w.Root()}
	w.opts.Outbox = q
	w.RepliesBehind(q)
	q.Resume()
	t.Cleanup(func() { q.Stop(time.Second) })
	hold := make(chan struct{})
	refuse := false
	gh.ReplyToThreadFn = func(org, repo string, n int, id, body string) error {
		<-hold
		if refuse {
			return errors.New("the thread is resolved")
		}
		gh.posted = append(gh.posted, id+": "+body)
		return nil
	}
	draft := func() mission.Task {
		t.Helper()
		if _, err := w.DraftReply("cache", "frontend#5", "PRRT_1", "", "A map's enough: lookups are by key.", AsCrew("c1")); err != nil {
			t.Fatal(err)
		}
		task := mustLoad(t, w, "cache").Asking()
		if task == nil || task.Verb != mission.TaskReply {
			t.Fatalf("the task = %+v", task)
		}
		return *task
	}
	task := draft()
	a, err := w.AnswerTask("cache", task.N, AsYou, mission.ReplyPost)
	if err != nil || a.Next != "posting on thread PRRT_1 on frontend#5" || len(gh.posted) != 0 {
		t.Fatalf("answered: %+v, %v, posted %v before the press answered", a, err, gh.posted)
	}
	if m := mustLoad(t, w, "cache"); m.Replies[0].Posted == nil || len(m.Tasks) != 0 {
		t.Errorf("as you answer: %+v, tasks %+v", m.Replies[0], m.Tasks)
	}
	hold <- struct{}{}
	q.Wait()
	if len(gh.posted) != 1 || !slices.ContainsFunc(prLog(t, w), func(l string) bool { return strings.Contains(l, "replied on thread PRRT_1 on frontend#5") }) {
		t.Fatalf("posted %v, log %v", gh.posted, prLog(t, w))
	}

	// One GitHub won't take.
	task = draft()
	refuse = true
	if _, err := w.AnswerTask("cache", task.N, AsYou, mission.ReplyPost); err != nil {
		t.Fatal(err)
	}
	hold <- struct{}{}
	q.Wait()
	m := mustLoad(t, w, "cache")
	again := m.Asking()
	if m.Replies[1].Posted != nil || again == nil || again.Verb != mission.TaskReply || again.Reply != 2 ||
		!strings.Contains(again.Text, "couldn't be posted: could not post the reply on thread PRRT_1 on frontend#5: the thread is resolved") {
		t.Fatalf("refused: %+v, asked %+v", m.Replies[1], again)
	}
	if left, _ := outbox.In(w.Root(), ""); len(left) != 0 {
		t.Errorf("left in the outbox: %+v", left)
	}
}

// GitHub lists a commit's checks a few seconds after it's pushed. A pull
// request ws opened, looked at before they are, isn't ready to merge for
// having none: it waits on GitHub, which ws keeps looking at, until its
// checks are listed, or its head's been there long enough that it has
// none. The same goes for a head pushed to it since; not for one that
// was there before ws first looked.
func TestPRStep_NoChecksListedYet(t *testing.T) {
	w, _, _ := prFixture(t)
	at := time.Date(2026, 12, 1, 9, 41, 34, 0, time.UTC)
	w.opts.Now = func() time.Time { return at }
	waits := func() bool { return WaitsOnGitHub(mustLoad(t, w, "cache")) }
	shown := func(head, checks string) mission.Headline {
		t.Helper()
		pr := &github.PR{Number: 5, HeadRefName: "one", State: "OPEN", Mergeable: "MERGEABLE", MergeState: "CLEAN", HeadRefOid: head, StatusRollup: checks}
		return headlineWith(t, w, PRIndex{"frontend": repoPRs{open: map[string]*github.PR{"one": pr}}})
	}
	const unlisted = "frontend#5: GitHub hasn't listed checks for its latest commit yet · nothing for you to do"

	// Opened by ws, and read by a page before the watch has looked.
	w.Missions.SeePR("cache", "frontend/one", mission.OpenedPR(5, false, at))
	w.Restarted() // its step's phase is kept from here
	if h := shown("a1", ""); h.Kind != mission.KindWaitingOn || h.Text != unlisted {
		t.Errorf("opened, a page's read: %+v", h)
	}
	// Three seconds on GitHub says it merges cleanly, and lists no checks.
	at = at.Add(3 * time.Second)
	watchPR(t, w, github.PR{State: "OPEN", Mergeable: "MERGEABLE", MergeState: "CLEAN", HeadRefOid: "a1"})
	if p := phaseOf(t, w, 1); p.Name != mission.PRStepOpen || !waits() {
		t.Fatalf("no checks listed yet: %+v, waits on GitHub %v", p, waits())
	}
	if h := shown("a1", ""); h.Court == mission.CourtYou || h.Text != unlisted || h.Action.Verb == mission.VerbMerge {
		t.Errorf("no checks listed yet: %+v", h)
	}
	// Listed, they're running; passed, it's yours to merge.
	at = at.Add(30 * time.Second)
	watchPR(t, w, github.PR{State: "OPEN", Mergeable: "MERGEABLE", HeadRefOid: "a1", StatusRollup: "pending"})
	if h := shown("a1", "pending"); h.Kind != mission.KindChecksRunning {
		t.Errorf("checks listed: %+v", h)
	}
	at = at.Add(5 * time.Minute)
	watchPR(t, w, github.PR{State: "OPEN", Mergeable: "MERGEABLE", HeadRefOid: "a1", StatusRollup: "success"})
	if p, h := phaseOf(t, w, 1), shown("a1", "success"); p.Name != mission.PRStepReady || h.Kind != mission.KindMerge || h.Text != "frontend#5 is ready to merge: checks pass, no review needed" {
		t.Fatalf("checks passed: %+v, %+v", p, h)
	}

	// A commit pushed to it: its checks aren't listed at once either, as
	// a page reads it before the watch does, and as the watch sees it.
	if h := shown("b2", ""); h.Text != unlisted {
		t.Errorf("a new head, a page's read: %+v", h)
	}
	watchPR(t, w, github.PR{State: "OPEN", Mergeable: "MERGEABLE", HeadRefOid: "b2"})
	if p, h := phaseOf(t, w, 1), shown("b2", ""); p.Name != mission.PRStepOpen || !waits() || h.Text != unlisted {
		t.Fatalf("a new head: %+v, waits on GitHub %v, %+v", p, waits(), h)
	}
	// Still none a minute on: it has none, and it's yours.
	at = at.Add(mission.ChecksListedWithin)
	watchPR(t, w, github.PR{State: "OPEN", Mergeable: "MERGEABLE", HeadRefOid: "b2"})
	if p, h := phaseOf(t, w, 1), shown("b2", ""); p.Name != mission.PRStepReady || waits() || h.Text != "frontend#5 is ready to merge: no review or checks needed" {
		t.Fatalf("none after a minute: %+v, waits on GitHub %v, %+v", p, waits(), h)
	}

	// One that was there before ws looked: how new its head is isn't
	// known, and no checks is taken as none.
	w.Missions.SeePR("cache", "frontend/one", mission.SeenPR{Number: 6, Asked: true})
	for _, c := range []struct {
		why  string
		prev *mission.SeenPR
		want bool
	}{
		{"never seen", nil, false},
		{"another pull request's", &mission.SeenPR{Number: 4, Head: "a1", HeadAt: at.Format(time.RFC3339)}, false},
		{"seen by a ws that kept no head", &mission.SeenPR{Number: 5, Asked: true}, false},
		{"opened by ws", &mission.SeenPR{Number: 5, HeadAt: at.Format(time.RFC3339)}, true},
		{"its head moved", &mission.SeenPR{Number: 5, Head: "a1"}, true},
		{"its head a minute old", &mission.SeenPR{Number: 5, Head: "b2", HeadAt: at.Add(-mission.ChecksListedWithin).Format(time.RFC3339)}, false},
	} {
		if got := (mission.SeenPR{Number: 5}).WithHead(c.prev, "b2", true, at); got.Unlisted != c.want || got.Head != "b2" {
			t.Errorf("%s: %+v", c.why, got)
		}
		if got := (mission.SeenPR{Number: 5, Checks: "pending"}).WithHead(c.prev, "b2", true, at); got.Unlisted {
			t.Errorf("%s, with checks: %+v", c.why, got)
		}
		if got := (mission.SeenPR{Number: 5, Merged: true}).WithHead(c.prev, "b2", false, at); got.Unlisted {
			t.Errorf("%s, merged: %+v", c.why, got)
		}
	}
}
