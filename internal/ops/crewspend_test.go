package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/config"
	"github.com/withworkspace/workspace/internal/harness"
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

// Spending's priced as it's read: at list price, then at yours once you
// set one on Settings, which is kept in ws.local.toml; a model with no
// price is said to have none, its tokens counted and not its cost.
func TestSpendPricedAndSettings(t *testing.T) {
	w, _ := fixture(t, "## Goal\nCache the lookup.\n", "one")
	root := w.Root()
	if err := os.WriteFile(filepath.Join(root, "ws.toml"), []byte("[workspace]\norg = \"acme\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	for _, k := range []struct {
		harness string
		u       harness.Usage
	}{
		{"claude", harness.Usage{Model: "claude-opus-5-5", Output: 1_000_000}},
		{"codex", harness.Usage{Model: "gpt-5.5", Output: 7}},
	} {
		if err := spend.Keep(root, "run "+k.harness, spend.For{Mission: "cache", Kind: spend.Orchestrate}, k.harness, at, []harness.Usage{k.u}); err != nil {
			t.Fatal(err)
		}
	}
	s, err := w.Spend(SpendQuery{Mission: "cache"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Total != 20 || len(s.Unpriced) != 1 || s.Unpriced[0] != "codex/gpt-5.5" || len(s.Lines) != 2 {
		t.Fatalf("at list: %+v", s)
	}

	price := func(info SettingsInfo, key string) (Setting, bool) {
		for _, g := range info.Groups {
			for _, st := range g.Settings {
				if st.Section == "prices" && st.Key == key {
					return st, g.ID == "prices"
				}
			}
		}
		return Setting{}, false
	}
	info, err := w.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if st, ok := price(info, "claude-opus-5-5"); !ok || st.Kind != "price" || st.Source != "default" || st.Value.(config.Price).Output != 20 {
		t.Fatalf("opus = %+v, %v", st, ok)
	}
	if st, ok := price(info, "claude/*"); !ok || st.Value != nil || st.Label != "Everything on claude" {
		t.Fatalf("claude/* = %+v, %v", st, ok)
	}
	if _, err := w.SetSettings([]SettingChange{{Section: "prices", Key: "claude/*", Value: map[string]any{"input": 0.0, "output": 0.0}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.SetSettings([]SettingChange{{Section: "prices", Key: "gpt-5.5", Value: map[string]any{"output": -1.0}}}); err == nil {
		t.Fatal("a price below nothing was taken")
	}
	w.reload = true // as the daemon does: what Settings wrote is read
	s, _ = w.Spend(SpendQuery{Mission: "cache"})
	if s.Total != 0 || s.Lines[0].Priced != spend.PricedYours {
		t.Fatalf("a subscription at nothing: %+v", s)
	}
	data, _ := os.ReadFile(filepath.Join(root, config.LocalFileName))
	if !strings.Contains(string(data), `[prices."claude/*"]`) {
		t.Fatalf("ws.local.toml:\n%s", data)
	}
}
