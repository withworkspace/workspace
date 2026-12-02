package mission

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// Missions made up at random, at every kind of step, with whatever's
// around a step in whatever combination: crew in every state, tasks,
// the marks ws keeps, pull requests as GitHub might say they stand. Each
// is held to what the court's tests hold their few to: nothing panics,
// every headline says how it waits, and the phase a step's kind keeps
// puts the mission in the court its headline does.

var genNow = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

const genPlan = "## Z\n- Done.\n## Stops early\n- None.\n## Steps\n" +
	"1. Work: Find it.\n   - in: `api`\n" +
	"2. Work: Fix it.\n   - in: `api`\n   - check: `go test ./...` passes\n" +
	"3. Verify: It works.\n   - in: `api`\n   - check: the page loads\n" +
	"4. Review: The work.\n" +
	"5. Decide: Ship it?\n" +
	"6. Wait: The release is cut.\n   - on: you\n" +
	"7. Wait: It's published.\n   - on: the release workflow\n   - check: `test -f published` passes\n" +
	"8. Wait: It's deployed.\n   - on: the platform team\n" +
	"9. Open Pull Request\n   - in: `api`\n" +
	"10. Plan: What's next.\n" +
	"11. Work: Tidy up.\n   - in: `api`\n   - only if: there's anything to tidy\n" +
	"12. Land\n   - in: `records`\n"

// generated is a mission at step at (from 1), with what's around it
// picked by r, and what was picked, in words.
func generated(t *testing.T, r *rand.Rand) (Snapshot, string) {
	t.Helper()
	plan, err := ParsePlan(genPlan, nil)
	if err != nil {
		t.Fatal(err)
	}
	// One past its last step is every step passed: at Z.
	at := 1 + r.Intn(len(plan.Steps)+1)
	atZ := at > len(plan.Steps)
	ago := func(d time.Duration) *time.Time { v := genNow.Add(-d); return &v }
	pick := func(of ...string) string { return of[r.Intn(len(of))] }
	var said []string
	say := func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }

	m := &Mission{Slug: "s", Title: "T", Plan: plan, Capsules: []Capsule{{Repo: "api", Name: "fix"}, {Repo: "records", Name: "fix"}}}
	for i := 1; i < at; i++ {
		m.Stages = append(m.Stages, StageRecord{N: i, Of: len(plan.Steps), Text: plan.Steps[i-1].Text, Accepted: ago(2 * time.Hour)})
	}
	var rec StageRecord
	var step Step
	if atZ {
		say("at Z")
	} else {
		rec = StageRecord{N: at, Of: len(plan.Steps), Text: plan.Steps[at-1].Text, Started: ago(time.Hour)}
		step = plan.Steps[at-1]
		say("step %d (%s)", at, step.Type)
	}

	// Crew: none, or up to two, each somewhere.
	for i := 0; i < r.Intn(3); i++ {
		c := Crew{ID: fmt.Sprintf("c%d", i+1), Capsule: "api/fix", Started: genNow.Add(-time.Hour)}
		switch state := pick("working", "waiting", "asking", "permission", "done", "done-talking", "ended", "ended-done", "starting"); state {
		case "working":
			c.Activity, c.ActivityAt = ActivityWorking, ago(time.Second)
		case "waiting":
			c.Activity, c.ActivityAt, c.LastReply = ActivityWaiting, ago(time.Minute), "Which key?"
			c.Conversing = r.Intn(2) == 0
		case "asking":
			c.Status, c.StatusAt, c.Note = CrewAsking, ago(time.Minute), "Which key?"
		case "permission":
			c.Activity, c.ActivityAt, c.Notice = ActivityPermission, ago(time.Minute), "wants to run a command"
		case "done":
			c.Status, c.StatusAt, c.Note = CrewDone, ago(time.Minute), "did it"
			c.Activity, c.ActivityAt = ActivityWaiting, ago(time.Minute)
		case "done-talking":
			c.Status, c.StatusAt, c.Note = CrewDone, ago(time.Minute), "did it"
			c.Activity, c.ActivityAt, c.Conversing = ActivityWorking, ago(time.Second), true
		case "ended":
			c.Ended = ago(time.Minute)
		case "ended-done":
			c.Status, c.StatusAt, c.Note, c.Ended = CrewDone, ago(2*time.Minute), "did it", ago(time.Minute)
		case "starting":
			c.Starting = ago(time.Second)
		}
		// Crew are started on the steps crew do; at any other they're
		// beside it (left from a step before, or dispatched by hand).
		where := "off it"
		if step.Type == StepWork || step.Type == StepVerify {
			where = pick("on the step", "on the step", "off it")
		}
		say("%s %s", c.ID, where)
		if strings.HasSuffix(said[len(said)-1], "on the step") {
			rec.Crew = append(rec.Crew, c.ID)
		}
		said[len(said)-1] += " (" + func() string {
			switch {
			case c.Ended != nil && c.Status == CrewDone:
				return "ended, done"
			case c.Ended != nil:
				return "ended"
			case c.Starting != nil:
				return "starting"
			case c.Status != "":
				return c.Status + map[bool]string{true: ", talking"}[c.Conversing]
			}
			return c.Activity + map[bool]string{true: ", talking"}[c.Conversing]
		}() + ")"
		m.Crew = append(m.Crew, c)
	}

	// A round of checks, at a step that has them.
	if len(step.Checks) > 0 && len(rec.Crew) > 0 && r.Intn(2) == 0 {
		result := pick(CheckMet, CheckUnmet, CheckCantTell)
		round := CheckRound{N: 1, Crew: rec.Crew[0], Capsule: "api/fix", At: genNow.Add(-30 * time.Second), Results: []CheckResult{{Check: step.Checks[0].Text, Result: result}}}
		if c, ok := m.CrewByID(rec.Crew[0]); ok && c.Status == CrewDone && r.Intn(3) > 0 {
			round.Done = c.DoneKey() // of the done that stands
		}
		rec.Checks = []CheckRound{round}
		say("a round %s", result)
	}

	// Tasks of yours.
	tasks := pick("none", "none", "the step's", "a question", "both")
	if atZ && tasks != "none" {
		tasks = "a question"
	}
	switch tasks {
	case "the step's", "both":
		verb := map[string]string{StepWork: TaskChecks, StepVerify: TaskChecks, StepReview: TaskReview, StepDecide: TaskAnswer, StepLand: TaskLand,
			StepWait: TaskDo, StepOpenPR: TaskApprove, StepPlan: TaskApprove}[step.Type]
		if step.Type == StepWork && r.Intn(3) == 0 {
			verb = pick(TaskTime, TaskApprove)
		}
		m.TaskSeq++
		m.Tasks = append(m.Tasks, Task{N: m.TaskSeq, Kind: TaskYours, Verb: verb, Step: at, Text: "At the step.", By: "ws", At: genNow.Add(-time.Minute)})
		say("asked at it (%s)", verb)
		if r.Intn(2) == 0 {
			break
		}
		fallthrough
	case "a question":
		m.TaskSeq++
		m.Tasks = append(m.Tasks, Task{N: m.TaskSeq, Kind: TaskYours, Verb: TaskAnswer, Text: "Retry, or leave it?", By: pick("orchestrator", "ws", "c1"), At: genNow.Add(-time.Minute)})
		say("a question")
	}

	// The marks ws keeps.
	if !atZ && r.Intn(5) == 0 {
		m.Launching = &Launching{What: fmt.Sprintf("step %d", at), Since: genNow.Add(-time.Second)}
		say("launching")
	}
	switch r.Intn(6) {
	case 0:
		m.Orchestrating = &OrchestratorRun{For: "c1 (done)", Since: genNow.Add(-time.Second), Until: genNow.Add(time.Minute)}
		say("orchestrating")
	case 1:
		m.Orchestrating = &OrchestratorRun{For: "c1 (done)", Since: genNow.Add(-time.Hour), Until: genNow.Add(-time.Minute)}
		say("orchestrating, past its time")
	}
	if len(step.Checks) > 0 && step.Type != StepWait && r.Intn(5) == 0 {
		m.Checking = &Checking{Step: at, N: r.Intn(2), Of: 1, Command: "go test ./...", Crew: "c1", Since: genNow.Add(-time.Second), Until: genNow.Add(time.Minute)}
		say("checking")
	}
	// Crew are queued only where ws lets them be dispatched: a step crew
	// do, or an Open Pull Request step, to put right what's red.
	if (step.Type == StepWork || step.Type == StepVerify || step.Type == StepOpenPR) && r.Intn(8) == 0 {
		m.Dispatch = &Dispatch{Text: "Carry on.", Capsule: "api/fix", By: "ws", At: genNow, Stage: at}
		say("crew queued")
	}
	if r.Intn(8) == 0 {
		m.Waiting = &Proposal{Text: "the platform team", By: "orchestrator", At: genNow}
		say("waiting, as the orchestrator said")
	}
	if !atZ && r.Intn(10) == 0 {
		m.Moving = &Moving{Step: at - 1, Since: genNow.Add(-time.Second)}
		say("moving")
	}
	// An ending suggested, as the orchestrator or crew may at any step,
	// and do at Z.
	if r.Intn(12) == 0 || atZ && r.Intn(2) == 0 {
		how := pick("landed", "answered", "handed on", "only that it looks finished")
		c := &Conclusion{Text: "It's done.", By: "orchestrator", At: genNow.Add(-time.Minute), Z: []ZCheck{{Z: "Done.", Met: true, How: "seen"}}}
		switch how {
		case "landed":
			c.Ending = EndLanded
		case "answered":
			c.Ending = EndAnswered
		case "handed on":
			c.Ending, c.To = EndHandedOn, []string{"another"}
		}
		m.Conclude = c
		say("an ending suggested: %s", how)
	}
	// A pull request is written before there's one to see.
	writing := step.Type == StepOpenPR && r.Intn(4) == 0
	if writing {
		m.WritingPRs = []WritingPR{{Capsule: "api/fix", Step: at, By: "ws", Since: genNow.Add(-time.Second)}}
		say("writing its pull request")
	}
	if step.Type == StepWait {
		age := time.Duration(r.Intn(48)) * time.Hour
		rec.Watch = &Watch{Since: genNow.Add(-age)}
		say("waited %s", age)
	}
	if step.OnlyIf != "" && r.Intn(2) == 0 {
		rec.Go, rec.GoBy = ago(time.Minute), "you"
		say("started")
	}

	// Its capsule's pull request, as it was last seen, and as the views
	// then give it to the court.
	s := Snapshot{M: m, State: Active, Now: genNow}
	if atZ && r.Intn(2) == 0 {
		s.CapsulesLanded = true
		say("its work merged")
	}
	// What's beside its route: its documents' threads, its conversations,
	// a capsule back for your review, commits to land.
	if r.Intn(6) == 0 {
		doc := DocReplies{Doc: "mission:notes.md", Name: "notes.md", Waiting: 1, Threads: []string{"t3"}}
		switch what := pick("replies for you", "an agent answering", "to approve", "a change asked for", "a proposal to confirm"); what {
		case "replies for you":
			s.Threads.Replies = []DocReplies{doc}
		case "an agent answering":
			s.Threads.Answering = []DocReplies{doc}
		case "to approve":
			s.Threads.Approve = []DocReplies{doc}
		case "a change asked for":
			s.Threads.Blocking = []string{"t3"}
		case "a proposal to confirm":
			s.Threads.Proposed = []TalkProposed{{ID: "t4", Kinds: []string{"mission"}}}
		}
		say("a document thread")
	}
	if r.Intn(6) == 0 {
		b := &BriefingTalk{ID: "t1"}
		switch pick("answering", "waiting on you", "a revision to confirm", "open") {
		case "answering":
			b.Answering = true
		case "waiting on you":
			b.Waiting = true
		case "a revision to confirm":
			b.PlanWhy = "it drops a checkpoint"
		}
		s.Threads.Briefing = b
		say("the planner's conversation")
	}
	if r.Intn(10) == 0 {
		s.ReReview = []ReReview{{Capsule: "api/fix", Review: "r1", Answered: 1, Total: 2}}
		say("back for re-review")
	}
	if step.Type == StepLand && r.Intn(4) > 0 || r.Intn(10) == 0 {
		d := DirectFacts{Capsule: "records/fix", Branch: "main", Ahead: r.Intn(3), Dirty: r.Intn(4) == 0, Approved: r.Intn(2) == 0}
		s.Direct = []DirectFacts{d}
		say("records/fix %d ahead", d.Ahead)
	}
	if !writing && (step.Type == StepOpenPR || r.Intn(4) == 0) {
		seen := map[string]*SeenPR{
			"none":           nil,
			"opened":         {Number: 7},
			"needs nothing":  {Number: 7, Asked: true},
			"checks running": {Number: 7, Asked: true, Checks: "pending"},
			"checks failing": {Number: 7, Asked: true, Checks: "failure"},
			"changes asked":  {Number: 7, Asked: true, Checks: "success", Review: "CHANGES_REQUESTED"},
			"in review":      {Number: 7, Asked: true, Checks: "success", Review: "REVIEW_REQUIRED"},
			"approved":       {Number: 7, Asked: true, Checks: "success", Review: "APPROVED"},
			"conflicts":      {Number: 7, Asked: true, Conflict: true},
			"blocked":        {Number: 7, Asked: true, Checks: "success", Blocked: true},
			"merge unknown":  {Number: 7, Asked: true, Unknown: true},
			"unlisted":       {Number: 7, Asked: true, Unlisted: true},
			"a draft":        {Number: 7, Asked: true, Draft: true, Checks: "success"},
			"closed":         {Number: 7, Asked: true, Closed: true},
			"merged":         {Number: 7, Asked: true, Merged: true},
			"merged since":   {Number: 7, Asked: true, Checks: "success", Review: "APPROVED"},
			"auto-merging":   {Number: 7, Asked: true, Checks: "pending", Review: "APPROVED"},
			"moved on since": {Number: 7, Asked: true, Checks: "pending"},
		}
		how := pick("none", "opened", "needs nothing", "checks running", "checks failing", "changes asked", "in review", "approved", "conflicts", "blocked", "merge unknown", "unlisted",
			"a draft", "closed", "merged", "merged since", "auto-merging", "moved on since")
		if p := seen[how]; p != nil {
			m.Capsules[0].SeenPR = p
			f := PRFacts{Capsule: "api/fix", Ref: "api#7", Merged: p.Merged, Review: p.Review, Checks: p.Checks, Conflict: p.Conflict, Blocked: p.Blocked, MergeUnknown: p.Unknown, Unlisted: p.Unlisted, Unasked: !p.Asked}
			switch how {
			case "merged since":
				f.Merged = true // GitHub says so, and ws hasn't taken it in
			case "auto-merging":
				f.AutoMerge = true
			case "moved on since":
				f.Checks = pick("success", "failure") // what GitHub says now isn't what ws last saw
			}
			if !p.Closed {
				s.PRs = []PRFacts{f}
			}
		}
		say("pull request %s", how)
	}
	if !atZ {
		m.Stages = append(m.Stages, rec)
	}
	return s, strings.Join(said, "; ")
}

func TestGenerated_KeptAndShownAgree(t *testing.T) {
	const n = 20000
	failed := 0
	for seed := int64(1); seed <= n && failed < 25; seed++ {
		s, what := generated(t, rand.New(rand.NewSource(seed)))
		name := fmt.Sprintf("seed %d: %s", seed, what)
		func() {
			defer func() {
				if r := recover(); r != nil {
					failed++
					t.Errorf("%s: panicked: %v", name, r)
				}
			}()
			before := t.Failed()
			yieldsKeepTheRule(t, name, s)
			machineKeepsTheRule(t, name, s)
			exercised(t, name, s)
			if t.Failed() && !before {
				failed++
			}
		}()
	}
}

// exercised puts what can happen to any step to the step's kind, where
// its record puts it: nothing panics, and a phase it gives has a name
// and says how it waits.
func exercised(t *testing.T, name string, s Snapshot) {
	t.Helper()
	states, _ := s.M.StageProgress(s.Brief)
	st, ok := CurrentStage(states)
	if !ok {
		return
	}
	kind, ok := KindFor(st)
	if !ok {
		t.Errorf("%s: no kind", name)
		return
	}
	c := StepCtx{M: s.M, Step: st, Now: s.now(), Capsules: st.CapsulesIn(s.M), OrchestratorOn: true}
	p := kind.Adopt(c)
	task := &Task{N: 9, Kind: TaskYours, Verb: TaskChecks, Step: st.N}
	for _, e := range []StepEvent{
		{Kind: StepMoved}, {Kind: StepTick, Now: s.now().Add(72 * time.Hour)}, {Kind: StepRestarted}, {Kind: StepSettled},
		{Kind: StepAccepted, By: "you", Text: "done"}, {Kind: StepPassed, By: "ws", Text: "met"},
		{Kind: StepCrewDone, Who: "c1"}, {Kind: StepCrewDone, Who: "c1", Unchecked: true}, {Kind: StepTurnEnded, Who: "c1"}, {Kind: StepTurnEnded, Who: "c1", Settles: true},
		{Kind: StepCrewEnded, Who: "c1"}, {Kind: StepCrewEnded, Who: "c1", Stopped: true}, {Kind: StepWoke, Text: "checks"}, {Kind: StepChecked},
		{Kind: StepStarted, Text: StartFailed}, {Kind: StepStarted, Text: StartLaunched, Who: "c1"},
		{Kind: StepAnswered, By: "you", Text: "Go on", Task: task}, {Kind: StepAnswered, By: "you", Text: "Done", Task: task}, {Kind: StepAnswered, By: "you", Text: "No", Task: nil},
		{Kind: StepLooked}, {Kind: StepMarkedDone, By: "you", Text: "Done"}, {Kind: StepLanded, Text: "api/fix"}, {Kind: StepPRMerged, Text: "api/fix"}, {Kind: StepPROpened},
		{Kind: StepMergeAsked, By: "you", Text: "api#7", Said: "abc"}, {Kind: StepMergeFailed, Text: "no"}, {Kind: StepChecksFailed, Who: "c1", Text: "no"}, {Kind: StepLandAsked, By: "you", Text: "records/fix"}, {Kind: StepLandFailed}, {Kind: StepReadyAsked, By: "you", Text: "api#7"}, {Kind: StepLookAsked, By: "you"},
		{Kind: StepLooked, Results: []CheckResult{{Check: "x", Result: CheckCantTell, Evidence: "no"}}}, {Kind: StepAnswered, By: "you", Text: ChecksAgain, Task: task},
		{Kind: StepPlannerAsked, Text: "t1"}, {Kind: StepPlannerFailed, Text: "no"}, {Kind: StepTurnBegan}, {Kind: StepPlanProposed}, {Kind: StepPlanWritten, Text: "written"},
		{Kind: StepUpTried}, {Kind: StepToldCrew}, {Kind: StepSentBack}, {Kind: StepPassFailed, Text: "no"},
	} {
		next := kind.On(c, p, e)
		if np := next.Phase; np != nil && (np.Name == "" || np.Yield.Kind == "") {
			t.Errorf("%s: %s took it to a phase with no name or yield: %+v", name, e.Kind, np)
		}
		if x := next.Exit; x != nil && x.By == "" {
			t.Errorf("%s: %s passed it for nobody: %+v", name, e.Kind, x)
		}
	}
}
