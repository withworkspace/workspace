package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A part of the cache for these tests, made as a package's is.
func init() {
	DefineCache("store-test", `CREATE TABLE IF NOT EXISTS cache.kept (k TEXT PRIMARY KEY, v TEXT) WITHOUT ROWID`)
}

func keptIn(t *testing.T, db *DB, k string) (v string, ok bool) {
	t.Helper()
	err := db.Read(bg, func(tx *Tx) error {
		return tx.QueryRow(`SELECT v FROM cache.kept WHERE k = ?`, k).Scan(&v)
	})
	if err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	return v, err == nil
}

func TestCache_IsReadAndWrittenAsTheRecordsAre_ByACommandToo(t *testing.T) {
	db := own(t)
	cmd := borrow(t, db)
	// A command keeps something, in a transaction that writes records too.
	err := cmd.Write(bg, func(tx *Tx) error {
		if _, err := tx.Exec(`INSERT INTO cache.kept (k, v) VALUES ('a', 'kept by a command')`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO meta (key, value) VALUES ('test', 1)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// The daemon reads it, on its readers, and so does the command.
	for name, from := range map[string]*DB{"the daemon": db, "a command": cmd} {
		if v, ok := keptIn(t, from, "a"); !ok || v != "kept by a command" {
			t.Errorf("%s reads %q, %v", name, v, ok)
		}
	}
	// It's a file of its own, beside the records.
	if fi, err := os.Stat(CachePath(db.Root())); err != nil || fi.Size() == 0 {
		t.Errorf("the cache's file: %v", err)
	}
	// A transaction that fails keeps nothing in either.
	_ = cmd.Write(bg, func(tx *Tx) error {
		if _, err := tx.Exec(`INSERT INTO cache.kept (k, v) VALUES ('b', 'not kept')`); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO no_such_table VALUES (1)`)
		return err
	})
	if _, ok := keptIn(t, db, "b"); ok {
		t.Error("a write that failed kept something in the cache")
	}
}

func TestCache_IsNotInTheDaysCopy_AndIsMadeAgainWhereItsGone(t *testing.T) {
	root := t.TempDir()
	db, err := Own(root)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Write(bg, func(tx *Tx) error {
		_, err := tx.Exec(`INSERT INTO cache.kept (k, v) VALUES ('a', 'kept')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	// Taken again another day, the copy is of the records alone.
	if err := os.RemoveAll(BackupDir(root)); err != nil {
		t.Fatal(err)
	}
	db, err = Own(root)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := keptIn(t, db, "a"); !ok || v != "kept" {
		t.Errorf("after the daemon's gone and come back: %q, %v", v, ok)
	}
	db.Close()
	copies := Copies(root)
	if len(copies) != 1 {
		t.Fatalf("copies = %v", copies)
	}
	copied, err := sql.Open("sqlite", filepath.Join(BackupDir(root), copies[0])+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer copied.Close()
	var n int
	if err := copied.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE name = 'kept'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("the copy has the cache's table: %d, %v", n, err)
	}

	// The file removed, its tables are there again, empty, and the
	// records are as they were.
	for _, f := range []string{"", "-wal", "-shm"} {
		os.Remove(CachePath(root) + f)
	}
	db, err = Own(root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, ok := keptIn(t, db, "a"); ok {
		t.Error("what was in a cache that's gone is still read")
	}
	err = db.Write(bg, func(tx *Tx) error {
		_, err := tx.Exec(`INSERT INTO cache.kept (k, v) VALUES ('a', ?)`, time.Now().String())
		return err
	})
	if err != nil {
		t.Errorf("writing to a cache made again: %v", err)
	}
}
