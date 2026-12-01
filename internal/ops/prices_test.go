package ops

import (
	"os"
	"path/filepath"
	"testing"
)

// A workspace whose ws.toml is missing, or doesn't parse, still has its
// settings listed (ws show config, the Settings page), rather than a
// panic over prices it can't read.
func TestPriceSettingsWithoutReadableConfig(t *testing.T) {
	missing := t.TempDir()
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "ws.toml"), []byte("[workspace\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, root := range map[string]string{"missing": missing, "broken": broken} {
		if defs := priceSettings(root); len(defs) != 0 {
			t.Errorf("%s ws.toml: priceSettings = %d rows, want none", name, len(defs))
		}
		if len(SettingKeys(root)) == 0 {
			t.Errorf("%s ws.toml: SettingKeys is empty", name)
		}
	}
}
