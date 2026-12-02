package mission

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// A mission as a machine. Nothing here is kept: Machine reads where a
// mission stands, as phases, off what Resolve already works out (each
// headline's yield and path), and says what's wrong with it as one:
// a route nobody's on, a route that's behind something else and doesn't
// say so, a mark ws set and didn't clear. It's the read a stored machine
// would have to agree with, and until there is one, a look at where
// today's records leave a mission with no one on it.

// Phase is one thing a mission is in: where it is (Path), what it is
// there (Name: its headline's kind), how it waits, and since when.
type Phase struct {
	Path  string    `json:"path"`
	Name  string    `json:"name"`
	Yield Yield     `json:"yield"`
	Since time.Time `json:"since,omitzero"`
	Text  string    `json:"text,omitempty"`
}

func phaseOf(h Headline) Phase {
	return Phase{Path: h.Path, Name: string(h.Kind), Yield: h.Yield, Since: h.Since, Text: h.Text}
}

// Machine is where a mission stands, as phases.
type Machine struct {
	// Route is the phase of its route: where it is in its life (to
	// brief, parked, at Z), or what the step it's at is doing.
	Route Phase `json:"route"`
	// Step is the step of its plan it's at; 0 when it's at none.
	Step int `json:"step,omitempty"`
	// Kept is the phase the step's record keeps, for a step whose kind
	// is a machine (kind.go): what its kind last said, where the route's
	// phase is what its headlines come to. Nil for a kind that isn't one,
	// or a step reached before phases were kept.
	Kept *StepPhase `json:"kept,omitempty"`
	// Beside is what else it's in, beside its route, most pressing
	// first: crew, questions, documents' threads, conversations, pull
	// requests that aren't its step's.
	Beside []Phase `json:"beside,omitempty"`
	// Problems are what's wrong with it as a machine.
	Problems []Problem `json:"problems,omitempty"`
}

// The problems a machine can have.
const (
	// ProblemNobody: its route is at a step, or past its last, with no
	// one on it and nothing asked: stalled.
	ProblemNobody = "nobody"
	// ProblemMasked: where its route stands is yours to move, and no
	// headline says so, because something beside it is raised instead.
	ProblemMasked = "masked"
	// ProblemOverdue: an agent's or ws's turn ran past when it had to be
	// over, and what marks it wasn't cleared.
	ProblemOverdue = "overdue"
	// ProblemStale: a mark of ws's with nothing to say when it's over
	// has stood longer than StaleMark.
	ProblemStale = "stale"
	// ProblemDrift: the phase its step's record keeps waits in one court,
	// and what its headlines come to at that step in another: the kept
	// machine and the worked-out one disagree.
	ProblemDrift = "drift"
	// ProblemBehind: what its step keeps is as its pull request was last
	// seen, and GitHub has said something since that ws hasn't taken in
	// yet. Nothing's wrong unless it stands: ws looks again as a page's
	// fetch brings news, and every few minutes.
	ProblemBehind = "behind"
)

// StaleMark is how long a mark of ws's that has no time it must be over
// by (starting crew, moving on, setting up, writing a pull request, the
// planner's turn) may stand before it looks left behind.
var StaleMark = 20 * time.Minute

// Problem is one thing wrong with a mission as a machine.
type Problem struct {
	Kind  string    `json:"kind"`
	Path  string    `json:"path"`
	Text  string    `json:"text"`
	Since time.Time `json:"since,omitzero"`
}

// Wrong is whether the problem is something wrong now, rather than
// something that's only wrong if it stands.
func (p Problem) Wrong() bool { return p.Kind != ProblemBehind }

// Key identifies a problem across reads, so it's said once.
func (p Problem) Key() string { return p.Kind + "|" + p.Path + "|" + fmt.Sprint(p.Since.Unix()) }

// MachineOf reads the mission as a machine.
func MachineOf(s Snapshot) Machine {
	hs := s.Headlines()
	var m Machine
	if st, ok := s.currentStep(); ok && !s.State.Ended() && s.State != Archived {
		m.Step = st.N
	}
	route := -1
	for i, h := range hs {
		if OnRoute(h.Path) {
			route = i
			break
		}
	}
	switch {
	case route >= 0:
		m.Route = phaseOf(hs[route])
		if hs[route].Kind == KindStalled {
			m.Problems = append(m.Problems, Problem{Kind: ProblemNobody, Path: s.restPath(), Text: hs[route].Text})
		}
	case s.State == Parked:
		// Parked, with something beside it raised: it's still parked.
		m.Route = phaseOf(s.restingHeadline())
	default:
		// Nothing of the route's own is raised. Crew at it, or a question
		// asked of you, hold it; otherwise it's where it would rest, and
		// nothing says so.
		rest := yourHeadlines([]Headline{s.restingHeadline()})[0]
		if i := slices.IndexFunc(hs, func(h Headline) bool { return s.holdsRoute(h) }); i >= 0 {
			held := phaseOf(hs[i])
			m.Route = Phase{Path: s.restPath(), Name: held.Name, Yield: held.Yield, Since: held.Since, Text: held.Text}
			route = i
		} else {
			m.Route = phaseOf(rest)
			kind, text := ProblemMasked, fmt.Sprintf("%s, and no headline says so: %s is raised instead", strings.TrimSuffix(rest.Text, "."), hs[0].Kind)
			if rest.Kind == KindStalled {
				kind, text = ProblemNobody, fmt.Sprintf("%s, behind %s", rest.Text, hs[0].Kind)
			}
			m.Problems = append(m.Problems, Problem{Kind: kind, Path: rest.Path, Text: text})
		}
	}
	for i, h := range hs {
		if i != route {
			m.Beside = append(m.Beside, phaseOf(h))
		}
	}
	m.Problems = append(m.Problems, s.markProblems()...)
	if st, ok := s.currentStep(); ok && m.Step > 0 && s.State != Parked {
		m.Kept = st.Phase()
	}
	if p := m.Kept; p != nil {
		// Compared where the route's phase is the step's own headline:
		// held by crew beside it, or a question, the step is where it
		// was, and the mission's shown by what's more pressing.
		at, on := StepOfPath(m.Route.Path)
		on = on && route >= 0 && OnRoute(hs[route].Path)
		switch {
		case p.Yield.Kind == YieldBusy || p.Yield.Kind == YieldAgent:
			// A turn of ws's or an agent's: what's raised meanwhile isn't
			// its to say, but it has a time to be over by.
			if !p.Yield.Until.IsZero() && s.now().After(p.Yield.Until) {
				m.Problems = append(m.Problems, Problem{Kind: ProblemOverdue, Path: stepPath(m.Step, p.Name), Since: p.Since,
					Text: fmt.Sprintf("step %d's %s was to be over %s ago, and is still its phase", m.Step, p.Name, Elapsed(s.now().Sub(p.Yield.Until)))})
			}
		case on && at == m.Step && m.Route.Yield.Court() != CourtAgent && p.Yield.Court() != m.Route.Yield.Court():
			// Both at rest, in different courts. (A headline that's ws's
			// or an agent's turn is of something under way, which its
			// record catches up with: a merge ws is about to take in.)
			kind, text := ProblemDrift, fmt.Sprintf("step %d is kept as %s (%s), and reads as %s (%s)", m.Step, p.Name, p.Yield.Kind, m.Route.Name, m.Route.Yield.Kind)
			if st, ok := s.currentStep(); ok && st.Step.Type == StepOpenPR && s.asLastSeen(m.Route.Path, p.Yield.Court()) {
				kind = ProblemBehind
				text = fmt.Sprintf("step %d is kept as %s (%s), as its pull request was last seen; GitHub now says %s (%s), which ws takes in when it next looks", m.Step, p.Name, p.Yield.Kind, m.Route.Name, m.Route.Yield.Kind)
			}
			m.Problems = append(m.Problems, Problem{Kind: kind, Path: stepPath(m.Step, p.Name), Since: p.Since, Text: text})
		}
	}
	return m
}

// asLastSeen reports whether what's raised at path would be in court
// with the mission's pull requests as its record last saw them, in place
// of what GitHub says of them now: what's kept and what's shown then
// differ only by what ws hasn't taken in yet.
func (s Snapshot) asLastSeen(path string, court Court) bool {
	seen := s
	seen.PRs = nil
	for _, c := range s.M.Capsules {
		p := c.SeenPR
		if p == nil || p.Number == 0 || p.Closed {
			continue
		}
		seen.PRs = append(seen.PRs, PRFacts{Capsule: c.Repo + "/" + c.Name, Ref: fmt.Sprintf("%s#%d", c.Repo, p.Number), Merged: p.Merged,
			Review: p.Review, Checks: p.Checks, Conflict: p.Conflict, Blocked: p.Blocked, MergeUnknown: p.Unknown, Unlisted: p.Unlisted,
			Unasked: !p.Asked && p.Review == "" && p.Checks == "" && !p.Conflict && !p.Blocked})
	}
	for _, h := range seen.Headlines() {
		if h.Path == path {
			return h.Yield.Court() == court
		}
	}
	return false
}

// restPath is the path of the route where it rests: the step it's at,
// or where in its life it is.
func (s Snapshot) restPath() string {
	if st, ok := s.currentStep(); ok {
		return stepPath(st.N, "crew")
	}
	return s.restingHeadline().Path
}

// holdsRoute reports whether a headline beside the route holds it: crew
// who work on the mission (working, starting, asking, waiting for you),
// or a question asked of you, which is what the orchestrator leaves a
// mission with. Without a plan, a mission's route is its capsules' pull
// requests and what they have to land, so those hold it too.
func (s Snapshot) holdsRoute(h Headline) bool {
	if ids := CrewOfPath(h.Path); len(ids) > 0 {
		return slices.ContainsFunc(ids, func(id string) bool {
			c, ok := s.M.CrewByID(id)
			return ok && c.Role != RoleBriefing
		})
	}
	if strings.HasPrefix(h.Path, "task:") {
		return true
	}
	return s.M.Plan == nil && strings.HasPrefix(h.Path, "capsule:")
}

// markProblems is what's wrong with the marks ws keeps on the mission:
// one past the time it had to be over by, or one with no such time that
// has stood too long.
func (s Snapshot) markProblems() []Problem {
	m, now := s.M, s.now()
	var out []Problem
	overdue := func(path, what string, since, until time.Time) {
		if !until.IsZero() && now.After(until) {
			out = append(out, Problem{Kind: ProblemOverdue, Path: path, Since: since,
				Text: fmt.Sprintf("%s was to be over %s ago, and is still marked", what, Elapsed(now.Sub(until)))})
		}
	}
	stale := func(path, what string, since time.Time) {
		if !since.IsZero() && now.Sub(since) > StaleMark {
			out = append(out, Problem{Kind: ProblemStale, Path: path, Since: since,
				Text: fmt.Sprintf("%s has been marked for %s, with nothing to say when it's over", what, Elapsed(now.Sub(since)))})
		}
	}
	if r := m.Orchestrating; r != nil {
		overdue(routePath("deciding"), "the orchestrator's run", r.Since, r.Until)
	}
	if c := m.Checking; c != nil {
		overdue(stepPath(c.Step, "checking"), fmt.Sprintf("checking step %d", c.Step), c.Since, c.Until)
	}
	if l := m.Launching; l != nil {
		stale(routePath("starting"), "starting crew", l.Since)
	}
	if mv := m.Moving; mv != nil {
		stale(routePath("passing"), fmt.Sprintf("moving on from step %d", mv.Step), mv.Since)
	}
	if su := m.SettingUp; su != nil {
		stale(routePath("setting-up"), "setting up its capsules", su.Since)
	}
	if p := m.Planning; p != nil {
		stale("talk:"+p.In, "the planner's turn in "+p.In, p.Since)
	}
	for _, p := range m.WritingPRs {
		stale(writingPath(p), "writing "+p.Capsule+"'s pull request", p.Since)
	}
	for _, c := range m.Crew {
		if c.Starting != nil && s.running(c) {
			stale(crewPath(c.ID), "starting "+c.ID, *c.Starting)
		}
	}
	return out
}
