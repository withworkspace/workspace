package mission

import "time"

// Open Pull Request, as a machine. What opens the pull request, writes
// it, sends a capsule that won't merge back to its crew and reads what
// GitHub says of it is ws's (ops' openPRStep, WatchPRs): each time one
// of those has moved it, ws says where the step now stands, and its kind
// keeps that as its phase. Its phases:
//
//	opening      ws is opening the pull request, or pull requests
//	writing      the PR writer is writing it, for ws to open
//	crew         crew are at work in its capsule: merging its base in
//	             before it's opened, or fixing what's red once it is
//	asking       it's open, and GitHub hasn't said how it stands
//	open         it waits on its checks, or a review
//	red          its checks fail, changes are asked for, or it conflicts
//	ready        it's ready to merge: yours
//	yours        ws asked you something of it (it couldn't be opened, a
//	             review's wanted first, a draft is green)
//
// It's passed when the pull request merges, or by whoever accepts it.
type prKind struct{}

// The phases of an Open Pull Request step, which are also where ws says
// it stands (StepStood's Text).
const (
	PRStepOpening = "opening"
	PRStepWriting = "writing"
	PRStepCrew    = "crew"
	PRStepAsking  = "asking"
	PRStepOpen    = "open"
	PRStepRed     = "red"
	PRStepReady   = "ready"
	PRStepYours   = "yours"
)

// How long ws's own parts of an Open Pull Request step may take: opening
// it, hearing from GitHub how it stands, and the PR writer writing it.
var (
	prOpenWithin  = 5 * time.Minute
	prWriteWithin = 20 * time.Minute
)

// PRStandOf is where a pull request that's open stands, as GitHub was
// last seen to say: nothing known of it yet (asking), red, waiting on
// its checks or a review (open), or ready to merge.
func PRStandOf(p SeenPR) string {
	switch {
	case p.Review == "" && p.Checks == "" && !p.Conflict && !p.Blocked:
		// Nothing seen of how it stands. One that needs neither a review
		// nor checks reads so too: it's ready once GitHub's been asked.
		return PRStepAsking
	case p.Checks == "failure", p.Review == "CHANGES_REQUESTED", p.Conflict:
		return PRStepRed
	case p.Checks == "pending", p.Review == "REVIEW_REQUIRED", p.Blocked:
		return PRStepOpen
	}
	return PRStepReady
}

// prPhase is the phase a stand is, at now. who is the crew at work, for
// PRStepCrew.
func prPhase(stand, who string, now time.Time) (StepPhase, bool) {
	switch stand {
	case PRStepOpening:
		return StepPhase{Name: stand, Yield: busyYield(now.Add(prOpenWithin))}, true
	case PRStepWriting:
		return StepPhase{Name: stand, Yield: agentYield("PR writer", now.Add(prWriteWithin))}, true
	case PRStepCrew:
		return StepPhase{Name: stand, Yield: agentYield(who, time.Time{})}, true
	case PRStepAsking:
		return StepPhase{Name: stand, Yield: busyYield(now.Add(prOpenWithin))}, true
	case PRStepOpen:
		return StepPhase{Name: stand, Yield: outsideYield("GitHub")}, true
	case PRStepRed, PRStepReady:
		return StepPhase{Name: stand, Yield: doYou}, true
	case PRStepYours:
		return StepPhase{Name: stand, Yield: askYou}, true
	}
	return StepPhase{}, false
}

func (prKind) Enter(c StepCtx) Next {
	p, _ := prPhase(PRStepOpening, "", c.Now)
	return Next{Phase: &p, Effects: []Effect{{Kind: EffectOpenPR, Text: c.Done}}}
}

func (prKind) Adopt(c StepCtx) StepPhase {
	p, ok := prPhase(c.Stand, c.StandWho, c.Now)
	if !ok {
		p, _ = prPhase(PRStepYours, "", c.Now)
	}
	return p
}

func (prKind) On(c StepCtx, p StepPhase, e StepEvent) Next {
	switch e.Kind {
	case StepStood:
		next, ok := prPhase(e.Text, e.By, c.Now)
		if !ok {
			// Nothing's open, being written or asked: it couldn't be
			// opened, and nothing says so but this. It's yours.
			next, _ = prPhase(PRStepYours, "", c.Now)
		}
		if next.Name == p.Name && next.Yield.Who == p.Yield.Who {
			return Next{} // where it was
		}
		return Next{Phase: &next}
	case StepPRMerged:
		return Next{Exit: &StepExit{By: "ws", Why: e.Text + "'s pull request merged", Settled: "pull request merged", Plain: true,
			After: []Effect{{Kind: EffectUnask}}}}
	case StepPassed:
		// Every run of it merged, for a step with one in each of several
		// repos.
		return Next{Exit: &StepExit{By: e.By, Why: e.Text, Plain: true}}
	case StepAccepted:
		return Next{Exit: &StepExit{By: e.By, Why: e.Text}}
	case StepTick:
		if p.Yield.Until.IsZero() || !e.Now.After(p.Yield.Until) {
			return Next{}
		}
		switch p.Name {
		case PRStepOpening:
			// Opening it was lost (ws went while it was): open it again.
			again, _ := prPhase(PRStepOpening, "", e.Now)
			return Next{Phase: &again, Effects: []Effect{{Kind: EffectOpenPR}}}
		case PRStepAsking:
			// GitHub's said nothing of it in a while: it waits there.
			open, _ := prPhase(PRStepOpen, "", e.Now)
			return Next{Phase: &open}
		}
	}
	return Next{}
}
