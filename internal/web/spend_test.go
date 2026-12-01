package web

import (
	"net/http"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/harness"
	"github.com/withworkspace/workspace/internal/ops"
	"github.com/withworkspace/workspace/internal/spend"
)

// A mission's spending is served priced, and its followers are told as
// more is kept; the workspace's is served by day.
func TestSpend_Mission(t *testing.T) {
	s := startTest(t, t.TempDir(), &fakeWorkspace{}, nil)
	at := time.Now()
	keep := func(source string, out int64) {
		t.Helper()
		f := spend.For{Mission: "cache", Kind: spend.Crew, Subject: "c1", Step: 1}
		if err := spend.Keep(s.Root, source, f, "claude", at, []harness.Usage{{Model: "claude-opus-5-5", Output: out}}); err != nil {
			t.Fatal(err)
		}
	}
	keep("session a", 1_000_000)

	conn, _, err := dialSocket(t, s, s.Info().Origin())
	if err != nil {
		t.Fatal(err)
	}
	st := talkTo(t, conn)
	st.ask(SocketAsk{Op: SocketFollow, Topic: "spend:cache"})
	if got := st.next(3 * time.Second); got != "following spend:cache" {
		t.Fatalf("following: %q", got)
	}

	var info ops.Spending
	asks(t, s, "GET", "/api/spend?mission=cache", nil, &info)
	if info.Total != 20 || len(info.Lines) != 1 || info.Lines[0].Step != 1 || info.Lines[0].Priced != spend.PricedList {
		t.Fatalf("spend = %+v", info)
	}
	keep("session b", 500_000)
	if got := st.next(3 * time.Second); got != "changed spend:cache" {
		t.Fatalf("more kept: %q", got)
	}

	var all ops.Spending
	asks(t, s, "GET", "/api/spend", nil, &all)
	if all.Total != 30 || len(all.Lines) != 1 || all.Lines[0].Day == "" {
		t.Fatalf("the workspace's = %+v", all)
	}
	if res := asks(t, s, "GET", "/api/spend?since=yesterday", nil, nil); res.StatusCode != http.StatusBadRequest {
		t.Errorf("since not a day: %d", res.StatusCode)
	}
}
