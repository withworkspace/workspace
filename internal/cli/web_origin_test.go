package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/config"
	"github.com/withworkspace/workspace/internal/web"
)

func TestLinkOrigin_LeavesOutTheSignIn(t *testing.T) {
	for link, want := range map[string]string{
		"http://shop.localhost/auth?t=secret&next=%2F":      "http://shop.localhost",
		"http://shop.localhost:7080/auth?t=secret&next=%2F": "http://shop.localhost:7080",
		"http://127.0.0.1:41234/auth?t=secret&next=%2Fteam": "http://127.0.0.1:41234",
	} {
		if got := linkOrigin(link); got != want {
			t.Errorf("linkOrigin(%q) = %q, want %q", link, got, want)
		}
	}
}

func TestWebOrigin_WithoutNamesIsThePort(t *testing.T) {
	t.Setenv("WS_ROUTES", t.TempDir())
	info := web.Info{Port: 41234}
	if got := webOrigin(t.TempDir(), info); got != "http://127.0.0.1:41234" {
		t.Errorf("webOrigin = %q, want the web UI's port", got)
	}
}

func TestWebOrigin_NamesOnButNoRouterIsThePort(t *testing.T) {
	t.Setenv("WS_ROUTES", t.TempDir())
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, config.LocalFileName), []byte("[router]\nenabled = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// No route file and none coming: it waits its while, then the port.
	was := webNameWait
	webNameWait = 300 * time.Millisecond
	t.Cleanup(func() { webNameWait = was })
	start := time.Now()
	info := web.Info{Pid: 10, Port: 41234}
	if got := webOrigin(root, info); got != "http://127.0.0.1:41234" {
		t.Errorf("webOrigin = %q, want the web UI's port", got)
	}
	if d := time.Since(start); d < webNameWait || d > webNameWait+time.Second {
		t.Errorf("waited %s, want about %s", d, webNameWait)
	}
}
