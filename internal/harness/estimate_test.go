package harness

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/withworkspace/workspace/internal/acp"
)

// estimateRecord is a record of one session: a prompt, the agent thinking
// and calling a tool, the tool's result, its reply, the turn's end; then a
// second turn that edits a file (its diff not sent back to the agent).
const estimateRecord = `{"at":"2026-11-29T10:00:00Z","session":"s1"}
{"at":"2026-11-29T10:00:01Z","sent":[{"type":"text","text":"` + "PPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPPP" + `"}]}
{"at":"2026-11-29T10:00:02Z","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"TTTTTTTT"}}}
{"at":"2026-11-29T10:00:03Z","update":{"sessionUpdate":"tool_call","toolCallId":"a","title":"ls","rawInput":{"c":"ls"}}}
{"at":"2026-11-29T10:00:04Z","update":{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"completed","content":[{"type":"content","content":{"type":"text","text":"` + "RRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRRR" + `"}}]}}
{"at":"2026-11-29T10:00:05Z","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"done, ok"}}}
{"at":"2026-11-29T10:00:06Z","stop":"end_turn"}
{"at":"2026-11-29T10:01:00Z","sent":[{"type":"text","text":"edit"}]}
{"at":"2026-11-29T10:01:01Z","update":{"sessionUpdate":"tool_call","toolCallId":"b","title":"edit","rawInput":{"p":"f"}}}
{"at":"2026-11-29T10:01:02Z","update":{"sessionUpdate":"tool_call_update","toolCallId":"b","status":"completed","content":[{"type":"diff","path":"f","oldText":"` + "OOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOOO" + `","newText":"NNNN"}]}}
{"at":"2026-11-29T10:01:03Z","stop":"end_turn"}
`

func recordLines() [][]byte {
	return bytes.Split(bytes.TrimSpace([]byte(estimateRecord)), []byte("\n"))
}

// A turn is a call per round of tools: each reads the fixed prompt and
// the history from the cache, is sent what's new since the call before,
// and writes what it wrote. A diff isn't sent back.
func TestEstimateCalls(t *testing.T) {
	spent, _ := estimateSpent("cursor-model", recordLines(), "")
	var u Usage
	for _, s := range spent {
		if s.Model != "cursor-model" || !s.Estimated {
			t.Fatalf("got %+v", s)
		}
		u.Add(s.Usage)
	}
	// Call 1: sent the prompt (40), wrote thinking (8), the call's title
	// and input (2 + 10). Call 2: sent the result (84), wrote the reply
	// (8). Call 3: sent "edit" (4), wrote the call (4 + 9); its diff isn't
	// sent back, and no call follows it.
	call1 := Usage{CacheRead: estimateFixedTokens, Input: tokens(40), Output: tokens(8 + 2 + 10)}
	call2 := Usage{CacheRead: estimateFixedTokens + tokens(40+20), Input: tokens(84), Output: tokens(8)}
	call3 := Usage{CacheRead: estimateFixedTokens + tokens(40+20+84+8), Input: tokens(4), Output: tokens(4 + 9)}
	want := call1
	want.Add(call2)
	want.Add(call3)
	if u.Input != want.Input || u.Output != want.Output || u.CacheRead != want.CacheRead || u.CacheWrite != 0 {
		t.Fatalf("got %+v, want %+v", u, want)
	}
}

// A record read a part at a time (a crew's, every few minutes) comes to
// what it does read whole: the estimate carries on in last.
func TestEstimateCarriesOn(t *testing.T) {
	all := recordLines()
	sum := func(ss []Spent) (u Usage) {
		for _, s := range ss {
			u.Add(s.Usage)
		}
		return u
	}
	whole, _ := estimateSpent("m", all, "")
	for cut := 1; cut < len(all); cut++ {
		a, last := estimateSpent("m", all[:cut], "")
		b, _ := estimateSpent("m", all[cut:], last)
		if got, want := sum(append(a, b...)), sum(whole); got != want {
			t.Fatalf("cut at %d: got %+v, want %+v", cut, got, want)
		}
	}
}

// Another session in the record starts the history again.
func TestEstimateNewSession(t *testing.T) {
	again := estimateRecord + `{"at":"2026-11-29T11:00:00Z","session":"s2"}
{"at":"2026-11-29T11:00:01Z","sent":[{"type":"text","text":"hi"}]}
{"at":"2026-11-29T11:00:02Z","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hey"}}}
{"at":"2026-11-29T11:00:03Z","stop":"end_turn"}
`
	var e acpEstimate
	var last Usage
	for _, line := range bytes.Split(bytes.TrimSpace([]byte(again)), []byte("\n")) {
		var ev acp.Event
		if err := json.Unmarshal(line, &ev); err != nil {
			t.Fatal(err)
		}
		if u, ok := e.event(ev, "m"); ok {
			last = u
		}
	}
	if last.CacheRead != estimateFixedTokens || last.Input != tokens(2) {
		t.Fatalf("a new session's first call: got %+v, want only the fixed prompt from the cache", last)
	}
}

// A headless run whose agent said nothing of what it spent is estimated;
// one whose agent said is taken at its word.
func TestReadACPStreamEstimates(t *testing.T) {
	rep := readACPStream(estimateRecord)
	if len(rep.Usage) != 1 || !rep.Usage[0].Estimated || rep.Usage[0].Output == 0 {
		t.Fatalf("got %+v", rep.Usage)
	}
	said := strings.Replace(estimateRecord, `"stop":"end_turn"}`, `"stop":"end_turn","usage":{"input":3,"output":4}}`, 1)
	rep = readACPStream(said)
	if len(rep.Usage) != 1 || rep.Usage[0].Estimated || rep.Usage[0].Output != 4 {
		t.Fatalf("said: got %+v", rep.Usage)
	}
}
