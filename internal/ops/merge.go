package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/withworkspace/workspace/internal/execlog"
	"github.com/withworkspace/workspace/internal/github"
	"github.com/withworkspace/workspace/internal/mission"
	"github.com/withworkspace/workspace/internal/notification"
	"github.com/withworkspace/workspace/internal/outbox"
	"github.com/withworkspace/workspace/internal/pulls"
)

// When a pull request's asked to merge.
const (
	MergeNow   = "now"   // merge it now: it's ready
	MergeReady = "ready" // have it merge by itself once it can
	MergeOff   = "off"   // stop it merging by itself, or take it out of its merge queue
)

// MergeLeft is the status of a pull request taken out of its base
// branch's merge queue (asked with MergeOff).
const MergeLeft = "left"

// MergeAsk is a pull request asked to merge: when, and at the commit you
// saw it at (Head; "" for the one ws last showed). A branch pushed to
// since isn't merged: what's merged is what you looked at.
type MergeAsk struct {
	When string
	Head string
	// wait: a merge GitHub does in the background is followed here till
	// it's done, whoever's asking: it's being sent behind already (the
	// outbox's).
	wait bool
	// settled is told once it's known how the merge came out: merged or
	// not, at once or after being followed.
	settled func(merged bool)
}

// Merged is what came of asking a pull request to merge.
type Merged struct {
	Repo   string
	Number int
	When   string
	// Method is how it merges: squash, merge or rebase.
	Method string
	// Status is GitHub's: merged, pending (it's merging it), enqueued (in
	// its base's merge queue); for MergeReady, on; for MergeOff, off, or
	// left (MergeLeft: taken out of the queue).
	Status string
	// Queue: its base branch has a merge queue, which it's added to and
	// merges it in its turn, by the queue's own method (Method is "").
	Queue bool
	// Stack is the stack it's the top of, which merges whole with it, and
	// Below the layers under it that do.
	Stack int
	Below []int
	// Instead says the repo doesn't allow the method ws.toml asks for:
	// that method, which wasn't used.
	Instead string
	// Kept are branches left on GitHub that ws would have deleted, and why.
	Kept string

	id      string
	settled func(merged bool)
	branch  []string // the branches to delete once merged: its own, and the layers'
	delete  bool
}

func (m Merged) Ref() string { return fmt.Sprintf("%s#%d", m.Repo, m.Number) }

// what is what merges: the pull request, or its stack and every layer,
// bottom first (stack 2: api#25 and #26).
func (m Merged) what() string {
	if m.Stack == 0 {
		return m.Ref()
	}
	var layers []string
	for i, n := range append(append([]int{}, m.Below...), m.Number) {
		if i == 0 {
			layers = append(layers, fmt.Sprintf("%s#%d", m.Repo, n))
		} else {
			layers = append(layers, fmt.Sprintf("#%d", n))
		}
	}
	last := layers[len(layers)-1]
	return fmt.Sprintf("stack %d (%s and %s)", m.Stack, strings.Join(layers[:len(layers)-1], ", "), last)
}

func (m Merged) String() string {
	how := map[string]string{github.MethodSquash: "squashed", github.MethodMerge: "with a merge commit", github.MethodRebase: "rebased"}[m.Method]
	var s string
	switch m.Status {
	case github.MergeMerged:
		s = fmt.Sprintf("Merged %s, %s.", m.what(), how)
	case github.MergePending:
		s = fmt.Sprintf("Merging %s, %s.", m.what(), how)
		if how == "" {
			// Asked of the outbox, which finds how it merges as it sends it.
			s = fmt.Sprintf("Merging %s.", m.what())
		}
	case github.MergeEnqueued:
		s = fmt.Sprintf("Added %s to the merge queue.", m.what())
		if len(m.branch) > 0 {
			// Merged in the queue's time, not now: there's nothing of it
			// here by then to delete its branch.
			s += fmt.Sprintf(" Branch %s is not deleted once the queue merges it.", strings.Join(m.branch, ", "))
		}
	case "on":
		s = fmt.Sprintf("Auto-merge on for %s, %s.", m.Ref(), how)
		if m.Queue {
			s = fmt.Sprintf("%s joins the merge queue once it is ready.", m.Ref())
		}
	case "off":
		s = fmt.Sprintf("Auto-merge off for %s.", m.Ref())
	case MergeLeft:
		s = fmt.Sprintf("Removed %s from the merge queue.", m.Ref())
	}
	if m.Instead != "" {
		s += fmt.Sprintf(" Repo does not allow %s merges (set in ws.toml), so its default was used.", m.Instead)
	}
	if m.Kept != "" {
		s += " " + m.Kept
	}
	return s
}

// MergePR merges a pull request of one of the workspace's repos, now or
// once it can, or stops it merging by itself; a stack merges whole, from
// its top, and never in part. Where its base branch has a merge queue,
// merging it is adding it to the queue, which merges it in its turn by
// its own method; one in the queue already isn't asked for again, and
// stopping it takes it out. It's yours alone, and never goes round the
// base branch's rules (an admin could): what isn't ready is refused, with
// why. The method is the repo's, as GitHub allows it ([repos.x] merge
// says which, where it allows more than one). A merge GitHub does in the
// background is followed till it's done (the daemon's, behind; a
// command's, before it returns), and once it's merged, its branch is
// deleted where the repo doesn't do that itself.
func (w *Workspace) MergePR(repo string, number int, ask MergeAsk, by Actor) (Merged, error) {
	if !by.IsYou() {
		return Merged{}, refused("merge-is-yours", "merging a pull request is the user's: say it's ready in your handoff, or ask them")
	}
	gh := w.GitHub()
	if gh == nil {
		return Merged{}, refused("no-github", "could not merge: no GitHub access")
	}
	if r, ok := w.WS().ResolveAlias(repo); ok {
		repo = r
	}
	if !slices.Contains(w.WS().RepoNames, repo) {
		return Merged{}, invalid("%s is not a repo in this workspace", repo)
	}
	rc := w.Config().Repos[repo]
	when := ask.When
	if when == "" {
		when = MergeNow
	}
	if when != MergeNow && when != MergeReady && when != MergeOff {
		return Merged{}, invalid("merge now, ready or off, not %q", ask.When)
	}
	remote := w.WS().RemoteOf(repo)
	out := Merged{Repo: repo, Number: number, When: when, settled: ask.settled}
	ref := out.Ref()
	// Whoever's waiting to hear how it came out hears, however this
	// returns: but a merge being followed behind, which says when it's
	// done.
	following := false
	defer func() {
		if out.settled != nil && !following {
			out.settled(out.Status == github.MergeMerged)
		}
	}()

	pr, err := gh.PRFromNumber(remote.Owner, remote.Name, number)
	if err != nil {
		return out, &Upstream{Err: err}
	}
	switch {
	case pr.State == "MERGED" || pr.MergedAt != "":
		return out, refused("merged", "%s already merged", ref)
	case pr.State != "OPEN":
		return out, refused("closed", "%s is closed", ref)
	}
	if when == MergeOff {
		switch {
		case pr.Queued:
			if err := gh.LeaveQueue(remote.Owner, remote.Name, number); err != nil {
				return out, &Upstream{Err: err}
			}
			out.Status = MergeLeft
		case pr.AutoMergeRequest != nil:
			if err := gh.SetAutoMerge(remote.Owner, remote.Name, number, false, github.MergeAsk{}); err != nil {
				return out, &Upstream{Err: err}
			}
			out.Status = "off"
		case pr.QueueEnabled:
			return out, refused("not-set", "%s is not in the merge queue, and does not have auto-merge on", ref)
		default:
			return out, refused("not-set", "%s does not have auto-merge on", ref)
		}
		w.mergeAsked(repo)
		return out, nil
	}
	if pr.Queued {
		return out, queuedAlready(ref, pr.Queue)
	}

	kept, st := w.shownPR(repo, number)
	head := ask.Head
	if head == "" && kept != nil {
		head = kept.Head
	}
	if head != "" && pr.HeadRefOid != "" && head != pr.HeadRefOid {
		return out, refused("moved", "%s has new commits: review again before merging", ref)
	}
	if head == "" {
		head = pr.HeadRefOid
	}
	if pr.IsDraft {
		return out, refused("draft", "%s is a draft: mark it ready for review first", ref)
	}
	stackHeld, err := stackMerges(&out, st, number)
	if err != nil {
		return out, err
	}
	held, wait := mission.MergeHeld(mission.PRFacts{Ref: ref, Review: pr.ReviewDecision, Checks: pr.StatusRollup,
		Conflict: pr.Mergeable == "CONFLICTING", MergeUnknown: pr.Mergeable == "UNKNOWN", Blocked: pr.MergeState == "BLOCKED"})

	settings, err := w.mergeSettings(gh, repo)
	if err != nil {
		return out, &Upstream{Err: err}
	}
	out.Method = settings.Method(rc.Merge)
	if rc.Merge != "" && out.Method != rc.Merge {
		out.Instead = rc.Merge
	}
	out.delete = !settings.DeleteBranch
	if pr.QueueEnabled {
		// The queue's to merge, by its own method: none is asked for,
		// whatever ws.toml says of the repo's.
		out.Queue, out.Method, out.Instead = true, "", ""
	}

	if when == MergeReady && held != "" {
		switch {
		case !wait:
			return out, refused("not-waiting", "%s cannot auto-merge: %s, which waiting will not fix", ref, aboutIt(held, ref))
		case out.Stack > 0:
			return out, refused("stack-auto", "auto-merge is not available for stacks: merge once ready")
		case !settings.AutoMerge && !out.Queue:
			// A branch with a merge queue takes one left to join it once
			// it's ready, whatever the repo's setting.
			return out, refused("no-auto-merge", "%s has auto-merge off in its GitHub settings", repo)
		}
		if err := gh.SetAutoMerge(remote.Owner, remote.Name, number, true, github.MergeAsk{Head: head, Method: out.Method, Queue: out.Queue}); err != nil {
			return out, &Upstream{Err: err}
		}
		out.Status = "on"
		w.mergeAsked(repo)
		return out, nil
	}
	// Merge when ready, of one that's ready, is merging it now.
	if held != "" {
		if wait {
			return out, refused("not-ready", "%s cannot merge yet: %s. Use Merge when ready to merge once it can", ref, aboutIt(strings.TrimSuffix(held, " · nothing for you to do"), ref))
		}
		return out, refused("not-ready", "%s cannot merge: %s", ref, aboutIt(held, ref))
	}
	if stackHeld != "" {
		return out, refused("stack-not-ready", "stack %d cannot merge yet: %s", out.Stack, stackHeld)
	}
	out.branch = w.mergedBranches(pr, st, &out)
	m, err := gh.MergePR(remote.Owner, remote.Name, number, github.MergeAsk{Head: head, Method: out.Method, Queue: out.Queue})
	if err != nil {
		return out, &Upstream{Err: err}
	}
	if m.Status == github.MergeFailed {
		return out, refused("merge-failed", "GitHub did not merge %s: %s", ref, firstNonEmpty(m.Why, "no reason given"))
	}
	out.Status, out.id = m.Status, m.ID
	w.mergeAsked(repo)
	switch {
	case m.Status == github.MergeMerged:
		w.afterMerge(gh, &out)
	case m.Status == github.MergePending && w.opts.Life != nil && !ask.wait:
		// The daemon's: followed behind, for as long as a merge may take.
		following = true
		go func() {
			ctx, cancel := context.WithTimeout(w.opts.Life, followMergeFor)
			defer cancel()
			got := w.followMerge(ctx, gh, out)
			if out.settled != nil {
				out.settled(got.Status == github.MergeMerged)
			}
			if got.Status == github.MergePending && w.opts.Life.Err() == nil {
				// Nobody's waiting on it to be told: you are.
				w.notify(notification.Notification{Source: notification.SourcePulls, Kind: notification.MergeFailed, Attention: true,
					Text: fmt.Sprintf("GitHub hadn't said %s merged after %s: look at it there", out.what(), followMergeFor), Refs: []string{out.Ref()}})
			}
		}()
	case m.Status == github.MergePending:
		// A command's: it waits, as it would have for a merge done at once.
		ctx, cancel := context.WithTimeout(context.Background(), followMergeFor)
		defer cancel()
		if done := w.followMerge(ctx, gh, out); done.Status != "" {
			out = done
		}
	}
	return out, nil
}

// MergeMissionPR merges one of a mission's pull requests (repo#N), as
// MergePR does, at the commit its page last showed: the PR is found as the
// page finds it, from what the daemon keeps (missionPRView).
func (w *Workspace) MergeMissionPR(slug, target, when string, by Actor) (Merged, error) {
	m, err := w.load(slug)
	if err != nil {
		return Merged{}, err
	}
	repo, number, err := w.ParsePRRef(target)
	if err != nil {
		return Merged{}, invalid("%v", err)
	}
	head := ""
	found := false
	var kept *github.PR
	capsule := ""
	for _, c := range w.missionPRView(m).Capsules {
		if c.Repo == repo && c.PR != nil && c.PR.Number == number {
			head, found, kept, capsule = c.PR.HeadRefOid, true, c.PR, c.Repo+"/"+c.Name
		}
	}
	if !found {
		return Merged{}, refused("not-attached", "%s is not one of the mission's pull requests", target)
	}
	if out, behind, err := w.mergeAtStep(m, capsule, kept, when, by); behind || err != nil {
		return out, err
	}
	ask := MergeAsk{When: when, Head: head}
	if when == MergeNow || when == "" {
		// Not its step's to say: the capsule's marked as being merged
		// while GitHub's asked, so the mission's ws's for as long, and
		// what's seen of its pull requests is read again as it's known
		// how it came out, not left as it was fetched before.
		logFailed(w.Missions.SetMerging(slug, capsule, w.now().Add(followMergeFor+time.Minute)))
		ask.settled = func(bool) {
			// Merged, added to its base's merge queue or neither: as
			// GitHub now has it.
			w.seeAgain(slug)
			logFailed(w.Missions.SetMerging(slug, capsule, time.Time{}))
		}
	}
	out, err := w.MergePR(repo, number, ask, by)
	if err != nil {
		return out, err
	}
	w.youActed(slug, by)
	return out, nil
}

// queuedAlready refuses merging a pull request that's in its base's
// merge queue: it's merging, in its turn.
func queuedAlready(ref string, at *github.QueueEntry) error {
	return refused("queued", "%s is in the merge queue already%s", ref, at.Place())
}

// stackMerges says what of a stack merges with its layer: none of it
// where it isn't in one; the whole stack, asked of its top; never part of
// one. held is the first layer below that isn't ready to merge, as the
// Reviews page says it, or "".
func stackMerges(out *Merged, st *pulls.Stack, number int) (held string, err error) {
	if st == nil || len(st.Layers) < 2 {
		return "", nil
	}
	if st.WorkedOut {
		return "", refused("chain", "%s builds on another pull request, not a GitHub stack: Workspace cannot merge part of it", out.Ref())
	}
	top := st.Layers[len(st.Layers)-1]
	if top.Number != number {
		return "", refused("stack-layer", "%s is in stack %d, which merges as a whole from its top: %s#%d", out.Ref(), st.Number, st.Repo, top.Number)
	}
	out.Stack = st.Number
	for _, l := range st.Layers[:len(st.Layers)-1] {
		if l.State != pulls.Ready && held == "" {
			held = fmt.Sprintf("#%d %s", l.Number, l.Words)
		}
		out.Below = append(out.Below, l.Number)
	}
	return held, nil
}

// shownPR is the pull request as ws last showed it (the Reviews page's
// list, or the page kept of it), and its stack: nothing's asked of
// GitHub but where neither has it.
func (w *Workspace) shownPR(repo string, number int) (*pulls.PR, *pulls.Stack) {
	svc := w.PRService()
	if svc == nil {
		return nil, nil
	}
	pr, st, err := svc.Known(repo, number)
	if err != nil {
		return nil, nil
	}
	return pr, st
}

// mergedBranches are the branches on GitHub that go once the merge has,
// where the repo doesn't delete them itself: its own and its stack's
// layers', but one in a fork, or one another open pull request is based
// on (GitHub would have it retargeted, but ws doesn't move someone's pull
// request under them).
func (w *Workspace) mergedBranches(pr *github.PR, st *pulls.Stack, out *Merged) []string {
	if !out.delete || pr.IsCrossRepository {
		return nil
	}
	merging := map[int]bool{out.Number: true}
	for _, n := range out.Below {
		merging[n] = true
	}
	branches := []string{pr.HeadRefName}
	if st != nil {
		for _, l := range st.Layers {
			if l.Number != out.Number && !l.Fork && l.Branch != "" {
				branches = append(branches, l.Branch)
			}
		}
	}
	var based []string
	if svc := w.PRService(); svc != nil {
		for _, o := range svc.Peek().All() {
			if o.Repo == out.Repo && !merging[o.Number] && slices.Contains(branches, o.Base) {
				based = append(based, o.Base)
				out.Kept = fmt.Sprintf("Branch %s kept: %s is based on it.", o.Base, o.Ref())
			}
		}
	}
	return slices.DeleteFunc(branches, func(b string) bool { return b == "" || slices.Contains(based, b) })
}

// followMergeFor is how long a merge GitHub does in the background is
// followed; followMergeEvery, how often it's asked how it's going (tests
// ask more often).
var followMergeFor = 3 * time.Minute

var followMergeEvery = 2 * time.Second

// followMerge asks GitHub how a merge it's doing in the background is
// going till it's done (or ctx is), then does what follows a merge, or
// says, in the feed, that it didn't go through. It returns the merge as
// it last stood.
//
// What GitHub keeps of the merge itself isn't always there to ask (it
// has answered Not Found for merges that went through), so where that
// doesn't say, the pull request does: merged, or closed without it. It's
// asked for as long as ctx lasts, and no longer: one that's said nothing
// by then is left to what's next seen of the pull request.
func (w *Workspace) followMerge(ctx context.Context, gh github.Client, m Merged) Merged {
	remote := w.WS().RemoteOf(m.Repo)
	tick := time.NewTicker(followMergeEvery)
	defer tick.Stop()
	said := false
	for {
		select {
		case <-ctx.Done():
			execlog.Note(w.Root(), "merge", "%s wasn't heard to have merged in the time it had: it's as it's next seen", m.Ref())
			w.mergeAsked(m.Repo)
			return m
		case <-tick.C:
		}
		got, err := gh.MergeStatus(remote.Owner, remote.Name, m.Number, m.id)
		if err != nil || got.Status == github.MergePending {
			if err != nil && !said {
				said = true
				execlog.Note(w.Root(), "merge", "asking how merging %s goes: %v: asking the pull request itself", m.Ref(), err)
			}
			pr, perr := gh.PRFromNumber(remote.Owner, remote.Name, m.Number)
			switch {
			case perr != nil || pr == nil:
				continue
			case pr.State == "MERGED" || pr.MergedAt != "":
				got = github.Merging{ID: m.id, Status: github.MergeMerged}
			case pr.State != "OPEN":
				got = github.Merging{ID: m.id, Status: github.MergeFailed, Why: "it was closed without merging"}
			default:
				continue
			}
		}
		switch got.Status {
		case github.MergePending:
			continue
		case github.MergeMerged:
			m.Status = got.Status
			w.mergeAsked(m.Repo)
			w.afterMerge(gh, &m)
		case github.MergeEnqueued:
			m.Status = got.Status
			w.mergeAsked(m.Repo)
		case github.MergeFailed:
			m.Status = got.Status
			w.mergeAsked(m.Repo)
			w.notify(notification.Notification{Source: notification.SourcePulls, Kind: notification.MergeFailed, Attention: true,
				Text: fmt.Sprintf("GitHub did not merge %s: %s", m.what(), firstNonEmpty(got.Why, "no reason given")), Refs: []string{m.Ref()}})
		}
		return m
	}
}

// afterMerge deletes the merged branches the repo doesn't delete itself.
// What isn't deleted is noted, never in the way: the merge is done.
func (w *Workspace) afterMerge(gh github.Client, m *Merged) {
	remote := w.WS().RemoteOf(m.Repo)
	for _, b := range m.branch {
		if err := gh.DeleteBranch(remote.Owner, remote.Name, b); err != nil {
			execlog.Note(w.Root(), "merge", "%s merged, but its branch %s wasn't deleted: %v", m.Ref(), b, err)
		}
	}
	m.branch = nil
}

// mergeAsked has what's said of the repo's pull requests asked of GitHub
// again: the missions' and the Reviews page's.
func (w *Workspace) mergeAsked(repo string) {
	w.opts.PRs.Forget(repo)
	if svc := w.PRService(); svc != nil {
		svc.Stale()
	}
}

// mergeSettingsFresh is how long what GitHub said of how a repo merges
// is trusted: it's a setting, changed rarely.
const mergeSettingsFresh = 10 * time.Minute

type keptMergeSettings struct {
	mu   sync.Mutex
	kept map[string]keptMergeSetting
}

type keptMergeSetting struct {
	at time.Time
	s  github.MergeSettings
}

// mergeSettings is how the repo's pull requests merge, as GitHub said
// lately.
func (w *Workspace) mergeSettings(gh github.Client, repo string) (github.MergeSettings, error) {
	k := &w.mergeKept
	k.mu.Lock()
	got, ok := k.kept[repo]
	k.mu.Unlock()
	if ok && time.Since(got.at) < mergeSettingsFresh {
		return got.s, nil
	}
	remote := w.WS().RemoteOf(repo)
	s, err := gh.RepoMergeSettings(remote.Owner, remote.Name)
	if err != nil {
		return s, err
	}
	k.mu.Lock()
	if k.kept == nil {
		k.kept = map[string]keptMergeSetting{}
	}
	k.kept[repo] = keptMergeSetting{at: time.Now(), s: s}
	k.mu.Unlock()
	return s, nil
}

// aboutIt is a headline's sentence about a pull request (ref), to follow
// a colon that's named it: "it" in its name's place, and no full stop.
func aboutIt(s, ref string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), ".")
	switch {
	case strings.HasPrefix(s, ref+"'s "):
		return "its " + strings.TrimPrefix(s, ref+"'s ")
	case strings.HasPrefix(s, ref+": "):
		return strings.TrimPrefix(s, ref+": ")
	case strings.HasPrefix(s, ref+" "):
		return "it " + strings.TrimPrefix(s, ref+" ")
	}
	if rest, ok := strings.CutPrefix(s, "Checks are failing on "+ref); ok {
		return "its checks are failing" + rest
	}
	return s
}

// Merging the pull request of the Open Pull Request step a mission is at
// is the step's: asked now, it's ws's from then (the step's merging),
// and GitHub is asked behind, from the outbox, so the page that asked
// isn't kept waiting on it and what's asked isn't lost with a daemon
// that stops. What comes of it comes back to the step: its merge, as
// any merge seen of it does (WatchPRs), or that it wasn't merged, with
// why, which you're told.
//
// Without an outbox (a command's), and for a stack, which merges whole,
// it's merged there and then (MergePR).

// mergeKind is the outbox's kind for it.
const mergeKind = "merge"

// mergeOp is a merge asked at a step, as the outbox keeps it.
type mergeOp struct {
	Mission string `json:"mission"`
	Step    int    `json:"step"`
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
	Head    string `json:"head,omitempty"`
}

func mergeOf(it outbox.Item) (mergeOp, bool) {
	var op mergeOp
	return op, json.Unmarshal(it.Op, &op) == nil && op.Repo != "" && op.Number > 0
}

// mergeLane is what merges of a pull request take turns on: it.
func mergeLane(repo string, number int) string { return fmt.Sprintf("merge %s#%d", repo, number) }

// MergeBehind has the merges asked at a step sent from q.
func (w *Workspace) MergeBehind(q *outbox.Queue) {
	q.Handle(mergeKind, outbox.Kind{Send: w.sendMerge, Made: w.mergeMade, Settled: w.mergeSettled})
}

// mergeAtStep asks the step a mission's at to have its pull request
// merged, where that's what's asked: now, by you, of the pull request of
// its Open Pull Request step (in capsule), not in a stack, with an
// outbox to send it from. behind is false where it isn't, and the merge
// is to be made as any other. What can be seen to stop it from what ws
// keeps of the pull request (kept) is refused here, as it is there.
func (w *Workspace) mergeAtStep(m *mission.Mission, capsule string, kept *github.PR, when string, by Actor) (out Merged, behind bool, err error) {
	if when != MergeNow && when != "" || !by.IsYou() || w.opts.Outbox == nil || kept == nil {
		return out, false, nil
	}
	st, ok := w.prStep(m, capsule)
	if !ok {
		return out, false, nil
	}
	repo, _, _ := strings.Cut(capsule, "/")
	if _, stack := w.shownPR(repo, kept.Number); stack != nil {
		return out, false, nil
	}
	out = Merged{Repo: repo, Number: kept.Number, When: MergeNow}
	ref := out.Ref()
	if st.MergingPR(w.now()) != "" {
		return out, true, refused("merging", "%s is being merged already", ref)
	}
	if kept.Queued {
		return out, true, queuedAlready(ref, kept.Queue)
	}
	if kept.IsDraft {
		return out, true, refused("draft", "%s is a draft: mark it ready for review first", ref)
	}
	if held, wait := mission.MergeHeld(mission.PRFacts{Ref: ref, Review: kept.ReviewDecision, Checks: kept.StatusRollup,
		Conflict: kept.Mergeable == "CONFLICTING", MergeUnknown: kept.Mergeable == "UNKNOWN", Blocked: kept.MergeState == "BLOCKED",
		Unlisted: kept.StatusRollup == "" && seenOf(m, capsule).ChecksUnlisted(kept.Number, kept.HeadRefOid)}); held != "" {
		if wait {
			return out, true, refused("not-ready", "%s cannot merge yet: %s. Use Merge when ready to merge once it can", ref, aboutIt(strings.TrimSuffix(held, " · nothing for you to do"), ref))
		}
		return out, true, refused("not-ready", "%s cannot merge: %s", ref, aboutIt(held, ref))
	}
	adv, err := w.advance(m.Slug, st.N, mission.StepEvent{Kind: mission.StepMergeAsked, Text: ref, Said: kept.HeadRefOid}, by)
	switch {
	case errors.Is(err, errStepMoved):
		return out, false, nil // the mission's moved on: merged as any other
	case err != nil:
		return out, true, err
	case adv.Said == "":
		return out, false, nil // its kind had nothing to say of it
	}
	out.Status = github.MergePending
	return out, true, nil
}

// sendMerge has GitHub merge it, and follows the merge till it's done.
func (w *Workspace) sendMerge(it outbox.Item) error {
	op, ok := mergeOf(it)
	if !ok {
		return errors.New("could not read what was to be merged")
	}
	out, err := w.MergePR(op.Repo, op.Number, MergeAsk{When: MergeNow, Head: op.Head, wait: true}, AsYou)
	var r *Refused
	switch {
	case errors.As(err, &r) && (r.Code == "merged" || r.Code == "queued"):
		return nil // merged already, or in the queue that will: what was asked for is so
	case err != nil:
		return err
	case out.Status == github.MergeMerged, out.Status == github.MergeEnqueued:
		return nil
	case out.Status == github.MergeFailed:
		return fmt.Errorf("GitHub did not merge %s", out.Ref())
	}
	return fmt.Errorf("GitHub hadn't said %s merged after %s", out.Ref(), followMergeFor)
}

// mergeMade says whether a merge a daemon stopped in the middle of
// asking for was made: the pull request says.
func (w *Workspace) mergeMade(it outbox.Item) (bool, error) {
	op, ok := mergeOf(it)
	gh := w.GitHub()
	if !ok || gh == nil {
		return false, errors.New("could not ask whether it merged")
	}
	remote := w.WS().RemoteOf(op.Repo)
	pr, err := gh.PRFromNumber(remote.Owner, remote.Name, op.Number)
	if err != nil || pr == nil {
		return false, fmt.Errorf("could not ask whether %s#%d merged: %v", op.Repo, op.Number, err)
	}
	return pr.State == "MERGED" || pr.MergedAt != "", nil
}

// seeAgain has GitHub asked of a mission's pull requests now, and what's
// changed acted on (WatchPRs): what the daemon keeps for its pages is
// what GitHub answers, so a page that reads as a merge is taken in isn't
// shown the pull request as it was before.
func (w *Workspace) seeAgain(slug string) {
	m, err := w.Missions.Load(slug)
	if err != nil || w.GitHub() == nil {
		return
	}
	ms := []*mission.Mission{m}
	if c := w.opts.PRs; c != nil {
		c.Within(MissionRepos(ms), 0)
		w.WatchPRs(BuildMissionViewsFrom(w.WS(), c.Get(w.WS(), w.GitHub(), MissionRepos(ms)), ms))
		return
	}
	w.WatchPRs(BuildMissionViews(w.WS(), w.GitHub(), ms))
}

// mergeSettled is told what came of the merges asked of a pull request:
// what's seen of it is read again, which takes a merge in as any is
// (passing its step); one that wasn't merged is the step's to hear, and
// yours, and isn't kept to send again: what's merged is what you looked
// at, and that may have moved.
func (w *Workspace) mergeSettled(_ string, sent, failed []outbox.Item) {
	for _, it := range slices.Concat(sent, failed) {
		op, ok := mergeOf(it)
		if !ok {
			continue
		}
		w.mergeAsked(op.Repo)
		w.seeAgain(op.Mission)
		e := mission.StepEvent{Kind: mission.StepSettled}
		if it.State == outbox.Failed {
			why := firstNonEmpty(strings.TrimSpace(it.Error), "no reason given")
			e = mission.StepEvent{Kind: mission.StepMergeFailed, Text: why}
			w.notify(notification.Notification{Source: notification.SourcePulls, Kind: notification.MergeFailed, Attention: true,
				Text: fmt.Sprintf("%s#%d wasn't merged: %s", op.Repo, op.Number, why), Refs: []string{fmt.Sprintf("%s#%d", op.Repo, op.Number)}})
			if q := w.opts.Outbox; q != nil {
				logFailed(q.Drop(it.ID))
			}
		}
		// The step it was asked at, if the mission's still there: passed
		// by its merge, it's nobody's to tell.
		if _, err := w.advance(op.Mission, op.Step, e, AsWS); err != nil && !errors.Is(err, errStepMoved) {
			w.stepFailed(op.Mission, op.Step, "say what came of merging at", err)
		}
	}
}
