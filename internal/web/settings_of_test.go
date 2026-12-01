package web

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/withworkspace/workspace/internal/ops"
)

// A group with no settings yet (Prices, before anything's been spent or
// priced) is served with an empty list, not null: the Settings page maps
// every group's settings, and null took the page down.
func TestSettingsOfEmptyGroupIsAList(t *testing.T) {
	out := SettingsOf(ops.SettingsInfo{Groups: []ops.SettingsGroup{{ID: "prices", Title: "Prices"}}})
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"settings":[]`) {
		t.Fatalf("want an empty settings list, got %s", b)
	}
}
