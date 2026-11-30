package mission

import (
	"fmt"
	"strings"
	"time"
)

// Yields. Whatever a mission is doing, at any depth (its route, a step of
// it, crew beside it, a document's threads), it's waiting in one of a
// few ways ws knows: on you, to answer, look or do; on an agent; on
// someone outside; on ws itself, between two things it does; or on
// nobody, at rest (not started, parked, over). That's its yield. A
// headline says which, and whose court it's in follows from it, in one
// place (Yield.Court), whatever raised it. Where it's raised is its
// path: route/step:3/checking, crew:c2, doc:<ref>.

// YieldKind is how a mission, or a part of it, waits.
type YieldKind string

const (
	YieldAsk     YieldKind = "ask"     // you: answer, or make a call
	YieldLook    YieldKind = "look"    // you: look at what was made, and approve it or not
	YieldDo      YieldKind = "do"      // you: do something yourself (merge, land, give a permission)
	YieldAgent   YieldKind = "agent"   // crew, or one of ws's agents (orchestrator, planner, judge)
	YieldOutside YieldKind = "outside" // someone or something outside ws: GitHub, a teammate, a deploy
	YieldBusy    YieldKind = "busy"    // ws itself, between two things it does
	YieldRest    YieldKind = "rest"    // nobody: it's not started, parked or over, and yours to take up when you choose
)

// Yield is what a phase waits in: how, on whom, and, for an agent or ws,
// by when it must be over, if anything says.
type Yield struct {
	Kind YieldKind `toml:"kind,omitempty" json:"kind,omitempty"`
	// Who is the agent (a crew's id, or a role: orchestrator, planner,
	// judge) or who's outside.
	Who string `toml:"who,omitempty" json:"who,omitempty"`
	// Until is when an agent's or ws's turn must be over by: past it,
	// it's no longer theirs. Zero when nothing says.
	Until time.Time `toml:"until,omitzero" json:"until,omitzero"`
}

// Court is whose court a yield puts a mission in. Nothing (an ended or
// archived mission) is no court.
func (y Yield) Court() Court {
	switch y.Kind {
	case YieldAsk, YieldLook, YieldDo, YieldRest:
		return CourtYou
	case YieldAgent, YieldBusy:
		return CourtAgent
	case YieldOutside:
		return CourtOutside
	}
	return CourtNone
}

// NeedsYou reports whether the yield waits on you for something now: to
// answer, look or do. One that rests is yours too, and waits on nothing.
func (y Yield) NeedsYou() bool {
	return y.Kind == YieldAsk || y.Kind == YieldLook || y.Kind == YieldDo
}

// The yields, as headlines are given them.
var (
	askYou  = Yield{Kind: YieldAsk}
	lookYou = Yield{Kind: YieldLook}
	doYou   = Yield{Kind: YieldDo}
	restYou = Yield{Kind: YieldRest}
)

func agentYield(who string, until time.Time) Yield {
	return Yield{Kind: YieldAgent, Who: who, Until: until}
}

func outsideYield(who string) Yield { return Yield{Kind: YieldOutside, Who: who} }

func busyYield(until time.Time) Yield { return Yield{Kind: YieldBusy, Who: "ws", Until: until} }

// Paths. The route's own phases are under route/: its lifecycle
// (route/briefing, route/parked, route/z…) and the step it's at
// (route/step:3/checking). What runs beside the route has a path of its
// own: crew:c2, task:4, doc:<ref>, talk:t3, capsule:api/fix/pr.

// RoutePrefix starts the path of every phase of a mission's route.
const RoutePrefix = "route/"

func routePath(phase string) string { return RoutePrefix + phase }

func stepPath(n int, phase string) string { return fmt.Sprintf("%sstep:%d/%s", RoutePrefix, n, phase) }

func crewPath(ids ...string) string { return "crew:" + strings.Join(ids, ",") }

// StepOfPath is the step a route path is at, and whether it's at one.
func StepOfPath(path string) (int, bool) {
	var n int
	rest, ok := strings.CutPrefix(path, RoutePrefix+"step:")
	if !ok {
		return 0, false
	}
	if _, err := fmt.Sscanf(rest, "%d", &n); err != nil {
		return 0, false
	}
	return n, true
}

// CrewOfPath is the crew a crew: path is of.
func CrewOfPath(path string) []string {
	ids, ok := strings.CutPrefix(path, "crew:")
	if !ok || ids == "" {
		return nil
	}
	return strings.Split(ids, ",")
}

// OnRoute reports whether a path is of the mission's route.
func OnRoute(path string) bool { return strings.HasPrefix(path, RoutePrefix) }

// Path is where a task of yours is raised: at its step of the route, or,
// a question (or a reply drafted) beside it.
func (t Task) Path() string {
	if t.Step > 0 {
		return stepPath(t.Step, t.Verb)
	}
	return fmt.Sprintf("task:%d", t.N)
}
