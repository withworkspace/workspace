package spend

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/harness"
	"github.com/withworkspace/workspace/internal/store/storetest"
)

func assistant(id string, out int) string {
	return `{"type":"assistant","timestamp":"2026-11-25T10:00:00Z","message":{"id":"` + id +
		`","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":` + strconv.Itoa(out) +
		`,"cache_creation_input_tokens":10,"cache_read_input_tokens":100}}}` + "\n"
}

func lines(t *testing.T, root, mission string) map[string]Line {
	t.Helper()
	got, err := Read(root, Query{Mission: mission})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Line{}
	for _, l := range got {
		out[l.Kind+" "+l.Model] = l
	}
	return out
}

// A run's spend is kept with its cost, by model; keeping it again
// replaces it rather than counting it twice.
func TestKeep(t *testing.T) {
	root := t.TempDir()
	storetest.Own(t, root)
	f := For{Mission: "m", Kind: Orchestrate, Subject: "run-1"}
	at := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	usage := []harness.Usage{{Model: "claude-haiku-5-5", Input: 5, Output: 50, CacheWrite: 500, CacheRead: 5000, Cost: 0.04}}
	for range 2 {
		if err := Keep(root, "run a", f, "claude", at, usage); err != nil {
			t.Fatal(err)
		}
	}
	if err := Keep(root, "run b", f, "claude", at, []harness.Usage{{Model: "claude-haiku-5-5", Output: 1}}); err != nil {
		t.Fatal(err)
	}
	l := lines(t, root, "m")["orchestrate claude-haiku-5-5"]
	if l.Output != 51 || l.CacheRead != 5000 || l.Cost != 0.04 || l.Costed {
		t.Fatalf("got %+v (one run had no cost of its own, so it's not all costed)", l)
	}
	if got := lines(t, root, ""); len(got) != 0 {
		t.Fatalf("the workspace's own: %+v", got)
	}
}

// A crew's session is read as it grows: only what's appended since, only
// whole lines, a message carried over two reads counted once, and a file
// that shrank (replaced) read again from the start.
func TestReadSession(t *testing.T) {
	root := t.TempDir()
	storetest.Own(t, root)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	f := For{Mission: "m", Kind: Crew, Subject: "c1"}
	read := func(want bool) {
		t.Helper()
		got, err := ReadSession(root, path, SessionSource("claude", "s"), f, "claude", "")
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("found something new: %v, want %v", got, want)
		}
	}
	output := func() int64 { return lines(t, root, "m")["crew claude-opus-5-5"].Output }
	write := func(s string, appending bool) {
		flag := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		if appending {
			flag = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		}
		file, err := os.OpenFile(path, flag, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		file.WriteString(s)
		file.Close()
	}

	write(assistant("m1", 10)+assistant("m1", 10)+assistant("m2", 20), false)
	read(true)
	if got := output(); got != 30 {
		t.Fatalf("output %d, want 30", got)
	}
	read(false) // nothing new

	// m2 carries on into what's appended, and a line isn't ended yet.
	half := assistant("m4", 40)
	write(assistant("m2", 20)+assistant("m3", 40)+half[:20], true)
	read(true)
	if got := output(); got != 70 {
		t.Fatalf("output %d, want 70", got)
	}
	write(half[20:], true) // a new message, ended now
	read(true)
	if got := output(); got != 110 {
		t.Fatalf("output %d, want 110", got)
	}

	// Replaced with less: read again from nothing.
	write(assistant("n1", 5), false)
	read(true)
	if got := output(); got != 5 {
		t.Fatalf("output %d, want 5", got)
	}

	// A harness that says nothing of what its crew spend isn't read.
	if got, err := ReadSession(root, path, SessionSource("cursor", "s"), f, "cursor", ""); got || err != nil {
		t.Fatalf("cursor: %v %v", got, err)
	}
}

// An ACP crew's spend is read from ws's own record of its session, on the
// model the crew was launched on where the agent doesn't say.
func TestReadSessionACPRecord(t *testing.T) {
	root := t.TempDir()
	storetest.Own(t, root)
	path := filepath.Join(t.TempDir(), "crew-c1.acp.jsonl")
	os.WriteFile(path, []byte(`{"at":"2026-11-25T10:00:00Z","sent":[{"type":"text","text":"go"}]}`+"\n"+
		`{"at":"2026-11-25T10:00:09Z","stop":"end_turn","usage":{"input":10,"output":2,"cacheRead":40}}`+"\n"), 0o644)
	f := For{Mission: "m", Kind: Crew, Subject: "c1"}
	if got, err := ReadSession(root, path, RecordSource("m", "c1"), f, "opencode", "big-pickle"); err != nil || !got {
		t.Fatalf("read: %v %v", got, err)
	}
	l := lines(t, root, "m")["crew big-pickle"]
	if l.Input != 10 || l.Output != 2 || l.CacheRead != 40 || l.Harness != "opencode" {
		t.Fatalf("got %+v", l)
	}
	// cursor-agent's ACP says nothing of what it spends: not read.
	if got, _ := ReadSession(root, path, RecordSource("m", "c2"), f, "cursor-acp", ""); got {
		t.Fatal("cursor-acp was read")
	}
}

// What's spent is kept by step: a crew's on the step it was at as its
// session was read, so a crew carried on to the next is split between
// them. And an estimate is said to be one.
func TestSteps(t *testing.T) {
	root := t.TempDir()
	storetest.Own(t, root)
	at := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	for step, out := range map[int]int64{1: 10, 2: 20} {
		f := For{Mission: "m", Kind: Crew, Subject: "c1", Step: step}
		if err := Keep(root, "session x", f, "claude", at, []harness.Usage{{Model: "opus", Output: out}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Keep(root, "run y", For{Mission: "m", Kind: Talk, Subject: "t1"}, "cursor-acp", at, []harness.Usage{{Model: "auto", Output: 5, Estimated: true}}); err != nil {
		t.Fatal(err)
	}
	got, err := Read(root, Query{Mission: "m"})
	if err != nil {
		t.Fatal(err)
	}
	byStep := map[int]int64{}
	var talk Line
	for _, l := range got {
		if l.Kind == Crew {
			byStep[l.Step] += l.Output
		} else {
			talk = l
		}
	}
	if byStep[1] != 10 || byStep[2] != 20 || len(byStep) != 2 {
		t.Fatalf("by step: %v", byStep)
	}
	if !talk.Estimated || talk.Output != 5 || talk.Subject != "t1" {
		t.Fatalf("the conversation's: %+v", talk)
	}
	if got, _ := Read(root, Query{Mission: "m", Kind: Talk, Subject: "t1"}); len(got) != 1 {
		t.Fatalf("one conversation's: %+v", got)
	}
	if got, _ := Read(root, Query{All: true, ByDay: true}); len(got) != 3 || got[0].Day != "2026-11-25" {
		t.Fatalf("by day: %+v", got)
	}
}
