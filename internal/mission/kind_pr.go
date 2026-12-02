package mission

import (
	"fmt"
	"strings"
	"time"
)

// Open Pull Request, as a machine. What opens the pull request, writes
// it, sends a capsule that won't merge back to its crew and reads what
// GitHub says of it is ws's (ops' openPRStep, WatchPRs): what those keep
// on the mission's record is where the step is. Its phases:
//
//	opening      ws is opening the pull request, or pull requests
//	writing      the PR writer is writing it, for ws to open
//	crew         crew are at work in its capsule: merging its base in
//	             before it's opened, or fixing what's red once it is
//	asking       it's open, and GitHub hasn't said how it stands
//	open         it waits on its checks, or a review
//	red          its checks fail, changes are asked for, or it conflicts
//	deciding     it's red, and the orchestrator's run is under way: it's
//	             looking at what to do about it
//	ready        it's ready to merge: yours
//	merging      you asked for it to be merged, and ws is having GitHub
//	             merge it
//	readying     its draft is being marked ready for review
//	yours        ws asked you something of it (it couldn't be opened, a
//	             review's wanted first, a draft is green)
//
// But for opening, which only ws finishing it leaves, they're where the
// mission's record puts the step (prRests), looked at again whenever
// something around it moves. It's passed when the pull request merges,
// or by whoever accepts it.
type prKind struct{}

// The phases of an Open Pull Request step.
const (
	PRStepOpening  = "opening"
	PRStepWriting  = "writing"
	PRStepCrew     = "crew"
	PRStepAsking   = "asking"
	PRStepOpen     = "open"
	PRStepRed      = "red"
	PRStepDeciding = "deciding"
	PRStepReady    = "ready"
	PRStepMerging  = "merging"
	PRStepReadying = "readying"
	PRStepYours    = "yours"
)

// How long ws's own parts of an Open Pull Request step may take: opening
// it, hearing from GitHub how it stands, and the PR writer writing it.
var (
	prOpenWithin  = 5 * time.Minute
	prWriteWithin = 20 * time.Minute
	prMergeWithin = 5 * time.Minute
	prReadyWithin = 2 * time.Minute
)

// ReadyingPR is the draft pull request (repo#N) the step's having marked
// ready for review now: "" when it isn't, or that's past its time.
func (st StageState) ReadyingPR(now time.Time) string {
	p := st.Phase()
	if p == nil || p.Name != PRStepReadying || st.Step == nil || st.Step.Type != StepOpenPR || now.After(p.Yield.Until) {
		return ""
	}
	return p.Text
}

// MergingPR is the pull request (repo#N) the step's being merged at now,
// as you asked: "" when it isn't, or the merge is past the time it had.
func (st StageState) MergingPR(now time.Time) string {
	p := st.Phase()
	if p == nil || p.Name != PRStepMerging || st.Step == nil || st.Step.Type != StepOpenPR || now.After(p.Yield.Until) {
		return ""
	}
	return p.Text
}

// PRStandOf is where a pull request that's open stands, as GitHub was
// last seen to say: nothing known of it yet (asking), red, waiting on
// its checks, a review or its turn in its base's merge queue (open), or
// ready to merge.
func PRStandOf(p SeenPR) string {
	switch {
	case p.Queued:
		// The queue's, whatever else is said of it meanwhile.
		return PRStepOpen
	case !p.Asked && p.Review == "" && p.Checks == "" && !p.Conflict && !p.Blocked:
		// Opened by ws, and GitHub hasn't said how it stands since. Once
		// it has, one with no review and no checks needs neither: ready.
		return PRStepAsking
	case p.Checks == "failure", p.Review == "CHANGES_REQUESTED", p.Conflict:
		return PRStepRed
	case p.Checks == "pending", p.Review == "REVIEW_REQUIRED", p.Blocked, p.Unknown, p.Unlisted && p.Checks == "":
		return PRStepOpen
	}
	return PRStepReady
}

// prPhase is the phase named, at now. who is the crew at work, for
// PRStepCrew.
func prPhase(name, who string, now time.Time) StepPhase {
	switch name {
	case PRStepOpening:
		return StepPhase{Name: name, Yield: busyYield(now.Add(prOpenWithin))}
	case PRStepMerging:
		// who is the pull request, here.
		return StepPhase{Name: name, Yield: busyYield(now.Add(prMergeWithin)), Text: who}
	case PRStepWriting:
		return StepPhase{Name: name, Yield: agentYield("PR writer", now.Add(prWriteWithin))}
	case PRStepCrew:
		return StepPhase{Name: name, Yield: agentYield(who, time.Time{})}
	case PRStepAsking:
		return StepPhase{Name: name, Yield: busyYield(now.Add(prOpenWithin))}
	case PRStepOpen:
		return StepPhase{Name: name, Yield: outsideYield("GitHub")}
	case PRStepRed, PRStepReady:
		return StepPhase{Name: name, Yield: doYou}
	}
	return StepPhase{Name: PRStepYours, Yield: askYou}
}

// prRests is where an Open Pull Request step rests, as the mission's
// record puts it: asked of you, or where its capsules' pull requests
// stand, the most pressing of several. With none of those, nothing's
// open and nothing says why: it's yours.
func prRests(c StepCtx) StepPhase {
	m, n := c.M, c.Step.N
	if _, asked := m.StepTask(n); asked || m.Dispatch != nil {
		// Asked of you at it, or crew queued for you to launch (to put
		// right what's red): yours.
		return prPhase(PRStepYours, "", c.Now)
	}
	// Each of its capsules is somewhere: crew at work in it (who have
	// its pull request in hand, whatever GitHub says of it), its pull
	// request being written, or open, as it was last seen. The step is
	// where the most pressing of them is, as its headlines are ordered:
	// what's yours, then what's an agent's or ws's, then what's outside.
	rank := map[string]int{PRStepRed: 1, PRStepReady: 2, PRStepWriting: 3, PRStepCrew: 4, PRStepAsking: 5, PRStepOpen: 6}
	best, who, since := "", "", c.Now
	take := func(stand, by string, at time.Time) {
		if best == "" || rank[stand] < rank[best] {
			best, who, since = stand, by, at
		}
	}
	if _, you := crewStands(m, c.Now, c.Capsules...); you != nil && len(c.Capsules) > 0 {
		// Crew at work in one of its capsules wait on you: yours.
		return prPhase(PRStepYours, "", c.Now)
	}
	for _, at := range c.Capsules {
		crew := ""
		for _, cr := range m.Crew {
			if cr.Capsule == at && cr.Role == "" && cr.onIt(m) {
				crew = cr.ID
			}
		}
		if crew != "" {
			take(PRStepCrew, crew, c.Now)
			continue
		}
		if p, writing := m.WritingPR(at); writing && p.Step == n {
			take(PRStepWriting, "", p.Since)
			continue
		}
		for _, capsule := range m.Capsules {
			seen := capsule.SeenPR
			if capsule.Repo+"/"+capsule.Name != at || seen == nil || seen.Number == 0 || seen.Merged || seen.Closed {
				continue
			}
			take(PRStandOf(*seen), "", c.Now)
		}
	}
	if r := m.Orchestrating; best == PRStepRed && r != nil && c.Now.Before(r.Until) {
		// What's to be put right on it is the orchestrator's first, and
		// its run is under way: yours only if that leaves it so.
		return StepPhase{Name: PRStepDeciding, Yield: agentYield(RoleOrchestrator, r.Until)}
	}
	return prPhase(best, who, since)
}

func (prKind) Enter(c StepCtx) Next {
	p := prPhase(PRStepOpening, "", c.Now)
	return Next{Phase: &p, Effects: []Effect{{Kind: EffectOpenPR, Text: c.Done}}}
}

func (prKind) Adopt(c StepCtx) StepPhase { return prRests(c) }

func (prKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	switch e.Kind {
	case StepMoved:
		// Something around it moved. While ws is opening it, or having
		// it merged, that's what it waits on; else it's where it now
		// rests.
		if p.Name == PRStepOpening || p.Name == PRStepMerging || p.Name == PRStepReadying {
			return Next{}
		}
		rests := prRests(c)
		if p.Name == PRStepOpen && rests.Name == PRStepAsking {
			// GitHub still hasn't said how it stands, and it's waited
			// its time for that already: it waits there.
			return Next{}
		}
		return to(p, rests)
	case StepPROpened:
		// ws has opened it, or tried: where that leaves it.
		return to(p, prRests(c))
	case StepReadyAsked:
		// Its draft's being marked ready for review: ws's, for the
		// moment GitHub takes.
		if p.Name == PRStepOpening || p.Name == PRStepMerging || p.Name == PRStepReadying {
			return Next{}
		}
		readying := StepPhase{Name: PRStepReadying, Yield: busyYield(c.Now.Add(prReadyWithin)), By: e.By, Text: e.Text}
		return Next{Phase: &readying}
	case StepMergeAsked:
		// Yours to ask, and from then ws's: GitHub is asked behind, and
		// what comes of it comes back (its merge, or why not).
		if p.Name == PRStepOpening || p.Name == PRStepMerging {
			return Next{}
		}
		merging := prPhase(PRStepMerging, e.Text, c.Now)
		merging.By = e.By
		return Next{Phase: &merging, Effects: []Effect{{Kind: EffectActed, By: e.By}, {Kind: EffectMerge, Text: e.Text, Why: e.Said}},
			Said: "Merging " + e.Text + "."}
	case StepMergeFailed:
		if p.Name != PRStepMerging {
			return Next{}
		}
		// It wasn't merged: where it stands again, with why in the log.
		next := to(p, prRests(c))
		next.Effects = []Effect{{Kind: EffectLog, Text: fmt.Sprintf("%s wasn't merged: %s", p.Text, strings.TrimSuffix(e.Text, "."))}}
		return next
	case StepSettled:
		// What ws was having done to it is over, and it hasn't merged
		// (it's in its base's merge queue): where it stands.
		if p.Name == PRStepMerging || p.Name == PRStepReadying {
			return to(p, prRests(c))
		}
	case StepPRMerged:
		return Next{Exit: &StepExit{By: "ws", Why: e.Text + "'s pull request merged", Settled: "pull request merged", Plain: true,
			After: []Effect{{Kind: EffectUnask}}}}
	case StepPassed:
		// Every run of it merged, for a step with one in each of several
		// repos.
		return Next{Exit: &StepExit{By: e.By, Why: e.Text, Plain: true}}
	case StepAccepted:
		return Next{Exit: &StepExit{By: e.By, Why: e.Text}}
	case StepRestarted:
		if p.Name == PRStepOpening {
			// Opening it went with the daemon before this one: open it
			// again.
			again := prPhase(PRStepOpening, "", c.Now)
			return Next{Phase: &again, Effects: []Effect{{Kind: EffectOpenPR}}}
		}
		if p.Name == PRStepMerging {
			// What's to be sent to GitHub is kept, and the daemon that
			// starts takes it up: it waits on that, for the time it has.
			return Next{}
		}
		return to(p, prRests(c)) // marking it ready went with the daemon before
	case StepTick:
		if p.Yield.Until.IsZero() || !e.Now.After(p.Yield.Until) {
			return Next{}
		}
		switch p.Name {
		case PRStepReadying:
			return to(p, prRests(c))
		case PRStepMerging:
			// Nothing came of asking for it to be merged, in the time it
			// had: where it stands, with that said.
			next := to(p, prRests(c))
			next.Effects = []Effect{{Kind: EffectLog, Text: fmt.Sprintf("nothing was heard of merging %s: it's where GitHub last said it stands", p.Text)}}
			return next
		case PRStepOpening:
			// Opening it was lost (ws went while it was): open it again.
			again := prPhase(PRStepOpening, "", e.Now)
			return Next{Phase: &again, Effects: []Effect{{Kind: EffectOpenPR}}}
		case PRStepAsking:
			// GitHub's said nothing of it in a while: it waits there.
			open := prPhase(PRStepOpen, "", e.Now)
			return Next{Phase: &open}
		case PRStepDeciding:
			// The orchestrator's run is past the time it had: it no
			// longer counts, as its mark says.
			return to(p, prRests(c))
		}
	}
	return Next{}
}
