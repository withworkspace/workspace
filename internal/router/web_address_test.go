package router

import (
	"testing"
	"time"
)

// A daemon just started writes its route file a moment after its web UI
// is up: the web UI's name is waited for until a router can know it, and
// not taken from a file of the daemon before.
func TestWebAddressWaitsForTheNameOfANewDaemon(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WS_ROUTES", dir)
	port := 80
	was := servingNow
	servingNow = func() int { return port }
	t.Cleanup(func() { servingNow = was })
	const root = "/x/shop"

	// Not written yet: wait.
	if _, ok, wait := webAddress(root, 10, 4000); ok || !wait {
		t.Fatalf("no route file: ok %v wait %v, want a wait", ok, wait)
	}
	// The daemon before's: not this one's, wait.
	Write(dir, File{PID: 9, Root: root, Name: "shop", Created: time.Now().Add(-time.Hour), Web: 3999})
	if _, ok, wait := webAddress(root, 10, 4000); ok || !wait {
		t.Fatalf("the daemon before's file: ok %v wait %v, want a wait", ok, wait)
	}
	// Just written: a router may not have read it yet.
	Write(dir, File{PID: 10, Root: root, Name: "shop", Created: time.Now().UTC().Truncate(time.Second), Web: 4000})
	if _, ok, wait := webAddress(root, 10, 4000); ok || !wait {
		t.Fatalf("a new file: ok %v wait %v, want a wait", ok, wait)
	}
	// Read by now.
	Write(dir, File{PID: 10, Root: root, Name: "shop", Created: time.Now().Add(-3 * time.Second), Web: 4000})
	if a, ok, _ := webAddress(root, 10, 4000); !ok || a != "http://shop.localhost/" {
		t.Fatalf("a file a router has read: %q %v", a, ok)
	}
	// No router yet: wait while the file is new, not after.
	port = 0
	if _, ok, wait := webAddress(root, 10, 4000); ok || !wait {
		t.Errorf("no router for a new file: ok %v wait %v, want a wait", ok, wait)
	}
	Write(dir, File{PID: 10, Root: root, Name: "shop", Created: time.Now().Add(-time.Minute), Web: 4000})
	start := time.Now()
	if _, ok := WebAddress(root, 10, 4000, 5*time.Second); ok || time.Since(start) > time.Second {
		t.Errorf("no router for an old file: ok %v after %s, want no name at once", ok, time.Since(start))
	}
}

func TestWebAddressHasTheNameOnceItsThere(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WS_ROUTES", dir)
	was := servingNow
	servingNow = func() int { return Fallback }
	t.Cleanup(func() { servingNow = was })
	go func() {
		time.Sleep(300 * time.Millisecond)
		Write(dir, File{PID: 10, Root: "/x/shop", Name: "shop", Created: time.Now().Add(-3 * time.Second), Web: 4000})
	}()
	if a, ok := WebAddress("/x/shop", 10, 4000, 3*time.Second); !ok || a != "http://shop.localhost:7080/" {
		t.Errorf("WebAddress = %q %v, want the name once the file's written", a, ok)
	}
}
