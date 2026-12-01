package harness

import (
	"encoding/json"
	"time"

	"github.com/withworkspace/workspace/internal/acp"
)

// What an ACP agent that doesn't say what it spends (cursor-agent's ACP
// sends no usage: not in a prompt's response, not as usage_update) is
// estimated to have spent, from ws's record of its session: everything
// it was sent and wrote is there, as text.
//
// A turn is one or more calls to the model: it writes (thinking, its
// reply, the tool calls it makes), its tools run, and their results go
// back to it in the next call. Each call is sent the whole session so
// far: the agent's own fixed prompt and everything since, read back from
// the cache, and what's new since the call before (the prompt, the
// results), sent as it is. So a call is estimated as cache reads of the
// fixed prompt and the history, input of what's new, and output of what
// it wrote. That's the shape Cursor's own figures have where it gives
// them (its CLI's result line: a fresh run read 13,312 tokens from the
// cache and was sent 353), and the fixed prompt is that run's.
//
// It's an estimate: text is counted at four characters a token, thinking
// that's left out of later calls is counted in, and what the agent does
// to its history itself (dropping old tool results, summarising a long
// session) isn't seen. The history is held to the model's window, which
// it can't be over.

const (
	// estimateFixedTokens is the agent's fixed prompt: its system prompt,
	// tools and the context it sends first (rules, skills), read from the
	// cache on every call.
	estimateFixedTokens = 13_000
	// estimateWindowTokens is the most of the session a call is sent.
	estimateWindowTokens = 300_000
	// estimateCharsPerToken is how much text is a token.
	estimateCharsPerToken = 4
)

// acpEstimate is an estimate under way, kept between reads of a crew's
// record (as SessionSpend's last): what the session's history holds, what
// the call under way was sent that's new, what it has written, and what
// its tools have answered, which the next call is sent.
type acpEstimate struct {
	Session string `json:"s,omitempty"`
	History int64  `json:"h,omitempty"` // characters
	New     int64  `json:"n,omitempty"`
	Wrote   int64  `json:"w,omitempty"`
	Back    int64  `json:"b,omitempty"`
	// Results: the call under way's tools have answered, so what the
	// agent writes next is another call.
	Results bool `json:"r,omitempty"`
}

func readACPEstimate(last string) acpEstimate {
	var e acpEstimate
	if last != "" {
		json.Unmarshal([]byte(last), &e) //nolint:errcheck // a last that isn't one starts afresh
	}
	return e
}

func (e acpEstimate) String() string {
	data, _ := json.Marshal(e)
	return string(data)
}

// tokens is characters as tokens, rounded up.
func tokens(chars int64) int64 {
	return (chars + estimateCharsPerToken - 1) / estimateCharsPerToken
}

// call ends the call under way, if it wrote anything: what it's estimated
// to have spent, on model.
func (e *acpEstimate) call(model string) (Usage, bool) {
	if e.Wrote == 0 {
		e.New += e.Back
		e.Back, e.Results = 0, false
		return Usage{}, false
	}
	history := min(tokens(e.History), estimateWindowTokens)
	u := Usage{
		Model:     model,
		CacheRead: estimateFixedTokens + history,
		Input:     tokens(e.New),
		Output:    tokens(e.Wrote),
		Estimated: true,
	}
	e.History += e.New + e.Wrote
	e.New, e.Wrote, e.Back, e.Results = e.Back, 0, 0, false
	return u, true
}

// event takes one event of the record, saying what a call it ended spent.
func (e *acpEstimate) event(ev acp.Event, model string) (Usage, bool) {
	switch {
	case ev.Session != "":
		if e.Session != "" && ev.Session != e.Session {
			*e = acpEstimate{} // another session: its history isn't this one's
		}
		e.Session = ev.Session
	case ev.Sent != nil:
		u, ok := e.call(model) // a turn that ended without saying
		for _, b := range ev.Sent {
			e.New += int64(len(b.String()))
		}
		return u, ok
	case ev.Stop != "" || ev.Error != "":
		return e.call(model)
	case ev.Update != nil:
		u, err := acp.ParseUpdate(ev.Update)
		if err != nil {
			return Usage{}, false
		}
		wrote, results := updateText(u)
		var spent Usage
		var ended bool
		if wrote > 0 && e.Results {
			spent, ended = e.call(model)
		}
		e.Wrote += wrote
		if results > 0 {
			e.Back += results
			e.Results = true
		}
		return spent, ended
	}
	return Usage{}, false
}

// updateText is how much of an update the agent wrote (its reply, its
// thinking, a tool call's input), and how much came back to it (a tool's
// result).
func updateText(u acp.SessionUpdate) (wrote, results int64) {
	switch u.Update {
	case acp.UpdateAgentChunk, acp.UpdateThoughtChunk:
		return int64(len(u.Block().String())), 0
	case acp.UpdateToolCall, acp.UpdateToolCallEdit:
		if u.Title != nil && u.Update == acp.UpdateToolCall {
			wrote += int64(len(*u.Title))
		}
		return wrote + int64(len(u.RawInput)), int64(len(u.RawOutput)) + toolText(u)
	}
	return 0, 0
}

// toolText is how much of a tool call's content went back to the agent:
// its text, not a diff (which shows the file before and after, where the
// agent's told only that its edit was made) or a terminal (whose output
// is the call's rawOutput).
func toolText(u acp.SessionUpdate) int64 {
	var n int64
	for _, c := range u.ToolContent() {
		if c.Type == "content" && c.Content != nil {
			n += int64(len(c.Content.String()))
		}
	}
	return n
}

// estimateACP is what a whole record is estimated to have spent, on
// model where the agent didn't say which.
func estimateACP(events []acp.Event, model string) []Usage {
	var e acpEstimate
	var out []Usage
	for _, ev := range events {
		if u, ok := e.event(ev, model); ok {
			out = addUsage(out, u)
		}
	}
	if u, ok := e.call(model); ok {
		out = addUsage(out, u)
	}
	return out
}

// estimateSpent is SessionSpend's for an ACP record whose agent doesn't
// say: lines read on from last (an acpEstimate, as String gives it).
func estimateSpent(model string, lines [][]byte, last string) ([]Spent, string) {
	e := readACPEstimate(last)
	var s spentBy
	for _, line := range lines {
		var ev acp.Event
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		if u, ok := e.event(ev, model); ok {
			s.add(atOr(ev.At), u)
		}
	}
	return s.out, e.String()
}

func atOr(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now()
	}
	return t
}
