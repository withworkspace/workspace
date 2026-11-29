package ops

import (
	"os"
	"testing"

	"github.com/withworkspace/workspace/internal/spend"
)

// A cursor-acp crew's record, which says nothing of what it spent, is
// estimated: kept on the step the crew is at, and on its role's model
// where it was launched on that.
func TestReadCrewSpend_EstimatedOnItsStep(t *testing.T) {
	w, _ := fixture(t, "## Goal\nCache the lookup.\n", "one")
	if err := w.Missions.WritePlan("cache", workPlan); err != nil {
		t.Fatal(err)
	}
	w.cur.cfg.Crew.Harness, w.cur.cfg.Crew.Model = "cursor-acp", "claude-haiku-5-5"
	w.Missions.StartCrew("cache", "cursor-acp", "")
	if _, err := w.Missions.JoinStage("cache", "c1", 1); err != nil {
		t.Fatal(err)
	}
	record := `{"at":"2026-11-29T10:00:00Z","session":"s1"}
{"at":"2026-11-29T10:00:01Z","sent":[{"type":"text","text":"Cache the lookup."}]}
{"at":"2026-11-29T10:00:02Z","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"On it."}}}
{"at":"2026-11-29T10:00:03Z","stop":"end_turn"}
`
	if err := os.WriteFile(w.Missions.ACPRecordPath("cache", "c1"), []byte(record), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, err := w.ReadCrewSpend(); n != 1 || err != nil {
		t.Fatalf("read %d crew, %v", n, err)
	}
	got, err := spend.Read(w.Root(), spend.Query{Mission: "cache"})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	l := got[0]
	if l.Kind != spend.Crew || l.Subject != "c1" || l.Step != 1 || l.Model != "claude-haiku-5-5" || !l.Estimated || l.Output == 0 {
		t.Fatalf("got %+v", l)
	}
}
