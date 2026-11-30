package router

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/withworkspace/workspace/internal/runs"
)

// NameOf is the name root goes by on the router, once its daemon has
// written its route file: what it asked for, or with a clash, what it was
// given (Names).
func NameOf(root string) (string, bool) {
	namesMu.Lock()
	defer namesMu.Unlock()
	if time.Since(namesAt) > 2*time.Second {
		files, _ := Read(Dir(), runs.Procs{}) // whose daemons are up is the router's to say
		names, namesAt = Names(files), time.Now()
	}
	n, ok := names[filepath.Clean(root)]
	if !ok {
		n, ok = names[root]
	}
	return n, ok
}

var (
	namesMu sync.Mutex
	names   map[string]string
	namesAt time.Time
)

// Address is where key (a run's, or "" for the web UI) of root is reached
// by name, when root has names and a router is serving them.
func Address(root, key string) (string, bool) {
	name, ok := NameOf(root)
	if !ok {
		return "", false
	}
	port := Serving()
	if port == 0 {
		return "", false
	}
	return Link(Host(key, name), port), true
}

// Published is whether the router answers for a run of root's by its name
// now: its route (key, at port) is in root's route file, and has been for
// long enough that the router has read it. A run is up on its port before
// its daemon has written its route (every couple of seconds), and a page
// that sends you to its name before then finds nothing there.
func Published(root, key string, port int) bool {
	path := filepath.Join(Dir(), fileName(filepath.Clean(root)))
	fi, err := os.Stat(path)
	if err != nil {
		return false
	}
	f, err := read(path)
	if err != nil {
		return false
	}
	return f.Routes[key].Port == port && time.Since(fi.ModTime()) > readEvery
}

// RunAddress is where a run is reached: by its name, when it has one, or
// at 127.0.0.1 and its port.
func RunAddress(root string, r runs.Run) string {
	if a, ok := Address(root, RunKey(r.Name, r.Worktree, r.Repo)); ok {
		return a
	}
	return r.Link()
}

// WebAddress is where root's web UI is reached by name, waiting up to
// within for a router to answer for it. A daemon just started writes its
// route file a moment after its web UI is up, takes the router's port
// about then, and a router reads the route files again only each
// readEvery: asked at once, there's no name yet. pid and web are the
// daemon's and its web UI's port, so a file from before isn't taken for
// its. It waits only while the route file is new: one that's been there a
// while with no router serving it won't have one by waiting.
func WebAddress(root string, pid, web int, within time.Duration) (string, bool) {
	until := time.Now().Add(within)
	for {
		a, ok, wait := webAddress(filepath.Clean(root), pid, web)
		if ok {
			return a, true
		}
		if !wait || time.Now().After(until) {
			return "", false
		}
		time.Sleep(webPoll)
	}
}

// webPoll is how often WebAddress looks again.
const webPoll = 100 * time.Millisecond

// webSettles is how long a new route file has for a router to answer for
// it.
const webSettles = 5 * time.Second

// webAddress is root's web UI by name, if a router answers for it now; if
// not, wait is whether it's worth looking again.
func webAddress(root string, pid, web int) (addr string, ok, wait bool) {
	files, _ := Read(Dir(), runs.Procs{}) // whose daemons are up is the router's to say
	i := slices.IndexFunc(files, func(f File) bool { return filepath.Clean(f.Root) == root })
	if i < 0 || files[i].PID != pid || files[i].Web != web {
		return "", false, true // its daemon hasn't written it yet
	}
	f := files[i]
	// A router that read the route files just before this one was written
	// doesn't know the name until it reads them again. Created is to the
	// second, rounded down.
	if time.Since(f.Created) <= readEvery+time.Second {
		return "", false, true
	}
	name, named := Names(files)[root]
	port := servingNow()
	if !named || port == 0 {
		return "", false, time.Since(f.Created) < webSettles
	}
	return Link(Host("", name), port), true, false
}
