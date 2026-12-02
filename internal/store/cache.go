package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"modernc.org/sqlite"
)

// Beside the records is what's kept only to save work, and can be made
// again: the passes of a run's units. It's a file of its own,
// .ws/cache/cache.db, attached to every connection to the records as
// "cache". So it's read and written as the records are, in their
// transactions and by their one writer, with no lock of its own for the
// processes that ask to wait on; but it isn't in the day's copy, it
// doesn't grow the file that is, and nothing's lost with it: its tables
// are made again when the records are next taken.

// CachePath is the cache's file.
func CachePath(root string) string { return filepath.Join(root, ".ws", "cache", "cache.db") }

// ownDriver is SQLite as the process that owns the records opens it: each
// connection it makes has the cache attached.
const ownDriver = "ws-records"

func init() {
	drv := &sqlite.Driver{}
	drv.RegisterConnectionHook(attachCache)
	sql.Register(ownDriver, drv)
}

// attachCache attaches the cache of the records dsn names, on a connection
// just opened to them. Its writes are as the records' are: kept through a
// crash of ws, not one of the machine.
func attachCache(conn sqlite.ExecQuerierContext, dsn string) error {
	records, _, _ := strings.Cut(dsn, "?")
	root := filepath.Dir(filepath.Dir(records))
	ctx := context.Background()
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS cache`, []driver.NamedValue{{Ordinal: 1, Value: CachePath(root)}}); err != nil {
		return fmt.Errorf("attaching the cache: %w", err)
	}
	_, err := conn.ExecContext(ctx, `PRAGMA cache.synchronous = NORMAL`, nil)
	return err
}

// cacheParts are the statements that make each part's tables in the cache.
var cacheParts = map[string]string{}

// DefineCache says the tables a package keeps in the cache, from an init:
// statements that make them where they aren't there (CREATE TABLE IF NOT
// EXISTS cache.unit …), run each time the records are taken, as the file
// may have been removed since. A table whose shape has to change is made
// under another name, and the old one dropped: what was in it is only a
// cache's.
func DefineCache(name, statements string) {
	if _, dup := cacheParts[name]; dup {
		panic("store: the cache's " + name + " is defined twice")
	}
	cacheParts[name] = statements
}

// makeCache has the cache's file there for readers to attach, written as
// the records are, with every part's tables in it.
func makeCache(ctx context.Context, root string, writer *sql.DB) error {
	if _, err := writer.ExecContext(ctx, `PRAGMA cache.journal_mode = WAL`); err != nil {
		return fmt.Errorf("the cache (%s): %w", CachePath(root), err)
	}
	for _, name := range slices.Sorted(maps.Keys(cacheParts)) {
		if _, err := writer.ExecContext(ctx, cacheParts[name]); err != nil {
			return fmt.Errorf("making the cache's %s: %w", name, err)
		}
	}
	return nil
}

// cacheDir makes the folder the cache's file is in.
func cacheDir(root string) error { return os.MkdirAll(filepath.Dir(CachePath(root)), 0o755) }
