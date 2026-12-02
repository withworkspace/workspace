package runs

import (
	"bufio"
	"context"
	"crypto/sha1" //nolint:gosec // git's own name for a file's contents, not a secret
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/withworkspace/workspace/internal/store"
)

// A task's run is one command, and a cached task is reused or run whole.
// A unit is a part of a run that could pass by itself (a test file, a
// test): the tool that runs them (a test runner, through a client of its
// own) asks ws which of its units have passed before with the same inputs,
// leaves those out, and has the rest kept as they pass. ws keeps the
// passes, works out each unit's key from the files the client names, and
// counts what was asked and reused. It never runs a unit, or knows what
// one is.
//
// A key is what a unit's files are, by their paths from the top of the
// repo, so a pass in one capsule is one in another where those files are
// the same, whatever else differs. The client is given WS_UNITS, the run's
// folder, in a task's environment; without it there's nothing to ask, and
// the tool runs everything, as it does where there's no ws.

// UnitsEnv is the variable a task's command is given: its run's folder,
// which ws unit reads to find the run it's asked from. UnitsBinEnv is the
// ws that started it, for a client to ask: the one on its PATH may be
// another build, which knows nothing of this run's.
const (
	UnitsEnv    = "WS_UNITS"
	UnitsBinEnv = "WS_UNITS_BIN"
)

// unitsBin is this ws, as a client is told to run it.
func unitsBin() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe
}

// unitKeyVersion is said in every unit's key: a change to what's in one
// makes every pass kept before it a miss.
const unitKeyVersion = "ws-unit-1"

// UnitValueMax is how much a unit's value may be: what the client wants
// back on a hit (how long it took, how many tests), not its output.
const UnitValueMax = 1 << 20

// UnitsKeptFor is how long a unit's pass is kept after it was last reused
// (or kept).
var UnitsKeptFor = 30 * 24 * time.Hour

const (
	// unitsTouchEvery is how often a pass that's reused is marked as used.
	unitsTouchEvery = time.Hour

	unitsFile = "units" // in a run's folder: what was asked and kept, a line each time
)

// Units' passes are kept in the cache beside the records (store.DefineCache),
// each under its key: the unit, the repo it's of, the run it passed in
// (origin) and when, when it was last reused, and the client's value.
func init() {
	store.DefineCache("units", `
		CREATE TABLE IF NOT EXISTS cache.unit (
			key TEXT PRIMARY KEY,
			id TEXT NOT NULL,
			repo TEXT NOT NULL,
			origin TEXT NOT NULL,
			ran INTEGER NOT NULL,
			used INTEGER NOT NULL,
			value TEXT
		) WITHOUT ROWID;
		CREATE INDEX IF NOT EXISTS cache.unit_used ON unit (used);
	`)
}

// ErrNoUnitsRun is ws unit asked from outside a task ws runs.
var ErrNoUnitsRun = errors.New("units are asked from inside a task ws runs, which is given " + UnitsEnv + ": it isn't set")

// UnitAsk is what a client asks of its units, or has kept of them. Files
// are named once, each by its path from where the run runs (or its whole
// path), and a unit's inputs are places in that list, so a file a thousand
// units read is read once.
type UnitAsk struct {
	// Salt is what every unit's key has besides its files: the client and
	// the runner, by their versions, and whatever of the runner's config
	// changes what a unit comes to.
	Salt  string   `json:"salt,omitempty"`
	Files []string `json:"files"`
	Units []UnitIn `json:"units"`
}

// UnitIn is one unit asked about, or to be kept.
type UnitIn struct {
	// ID is the unit's name, the same in every capsule (a test file by its
	// path from the top of the repo, a test by its id).
	ID string `json:"id"`
	// Inputs are the files it reads, as places in UnitAsk.Files, and Salt
	// what else its key has (what the client knows of it that no file says).
	Inputs []int  `json:"inputs"`
	Salt   string `json:"salt,omitempty"`
	// Key, to keep it, is the key it was given when it was asked about: it's
	// kept only if its files still come to that, as they'd not if one was
	// changed while it ran. Without one (a unit whose inputs were found by
	// running it) it's kept under what they come to now.
	Key string `json:"key,omitempty"`
	// Value is what the client is given back on a hit.
	Value json.RawMessage `json:"value,omitempty"`
	// Aside is one asked about for what's kept with it, not one of the
	// run's own units (the list of files a test read the last time, kept
	// under the test's own file): it's kept and found as any other, and
	// isn't counted.
	Aside bool `json:"aside,omitempty"`
}

// UnitFound is what's known of a unit asked about.
type UnitFound struct {
	ID string `json:"id"`
	// Key is its key, "" where it has none (Why says why): it's run, and
	// can't be kept.
	Key string `json:"key,omitempty"`
	// Hit is whether a pass of it is kept under Key, with Value what was
	// kept and From the run that passed.
	Hit   bool            `json:"hit"`
	Value json.RawMessage `json:"value,omitempty"`
	From  string          `json:"from,omitempty"`
	Why   string          `json:"why,omitempty"`
}

// UnitKept is what came of keeping a unit.
type UnitKept struct {
	ID   string `json:"id"`
	Key  string `json:"key,omitempty"`
	Kept bool   `json:"kept"`
	// Why is why it wasn't.
	Why string `json:"why,omitempty"`
}

// UnitCount is what a run's units came to: how many were asked about, how
// many of those were passes kept already (and so not run), and how many
// were kept as they passed.
type UnitCount struct {
	Asked  int `json:"asked"`
	Reused int `json:"reused"`
	Kept   int `json:"kept"`
}

// Ran is how many of those asked about had to be run.
func (c UnitCount) Ran() int { return c.Asked - c.Reused }

// UnitsRun is the run ws unit is asked from: the one $WS_UNITS names, with
// the store it's in.
func UnitsRun() (Store, Run, error) {
	dir := strings.TrimSpace(os.Getenv(UnitsEnv))
	if dir == "" {
		return Store{}, Run{}, ErrNoUnitsRun
	}
	s, err := StoreOf(dir)
	if err != nil {
		return Store{}, Run{}, err
	}
	r, err := load(dir, Procs{})
	if err != nil {
		return Store{}, Run{}, err
	}
	if !r.IsTask() {
		return Store{}, Run{}, fmt.Errorf("units are a task's, and %s is a service", r.Ref())
	}
	return s, r, nil
}

// LookUpUnits is what's kept of each unit of ask, asked from the run r, in
// ask's order: its key, and the pass kept under it where there is one. A
// run asked for fresh has no hits. What was asked and found is counted in
// the run.
func LookUpUnits(ctx context.Context, db *store.DB, r Run, ask UnitAsk, now time.Time) ([]UnitFound, error) {
	keys, whys, err := unitKeys(r.Record, ask)
	if err != nil {
		return nil, err
	}
	out := make([]UnitFound, len(ask.Units))
	var asked []string
	for i, u := range ask.Units {
		out[i] = UnitFound{ID: u.ID, Key: keys[i], Why: whys[i]}
		if keys[i] != "" && !r.Fresh {
			asked = append(asked, keys[i])
		}
	}
	if len(asked) > 0 {
		kept, err := unitsKept(ctx, db, asked, now)
		if err != nil {
			return nil, err
		}
		for i := range out {
			if e, ok := kept[out[i].Key]; ok && out[i].Key != "" {
				out[i].Hit, out[i].Value, out[i].From = true, e.value, e.from
			}
		}
	}
	// A unit asked about more than once (under each list of files it may
	// have read) is one unit, reused if any of them is a pass.
	hit := map[string]bool{}
	for i, u := range ask.Units {
		if !u.Aside {
			hit[u.ID] = hit[u.ID] || out[i].Hit
		}
	}
	count := UnitCount{Asked: len(hit)}
	for _, h := range hit {
		if h {
			count.Reused++
		}
	}
	return out, noteUnits(r.Path, count)
}

// keptUnit is a unit's pass as it's kept: the run it passed in, and what
// the client had kept with it.
type keptUnit struct {
	from  string
	value json.RawMessage
}

// unitsKept is the passes kept under keys, each marked as used now, so
// it's among the last to be dropped: only where it wasn't in the last
// hour, as a run asks about thousands and most were asked about lately.
func unitsKept(ctx context.Context, db *store.DB, keys []string, now time.Time) (map[string]keptUnit, error) {
	in, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	out := map[string]keptUnit{}
	var stale []string
	err = db.Read(ctx, func(tx *store.Tx) error {
		rows, err := tx.Query(`SELECT key, origin, value, used FROM cache.unit WHERE key IN (SELECT value FROM json_each(?))`, string(in))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var key, from string
			var value sql.NullString
			var used int64
			if err := rows.Scan(&key, &from, &value, &used); err != nil {
				return err
			}
			e := keptUnit{from: from}
			if value.Valid {
				e.value = json.RawMessage(value.String)
			}
			out[key] = e
			if now.Unix()-used > int64(unitsTouchEvery/time.Second) {
				stale = append(stale, key)
			}
		}
		return rows.Err()
	})
	if err != nil || len(stale) == 0 {
		return out, err
	}
	if in, err = json.Marshal(stale); err == nil {
		// Only their place in the queue to be dropped: a hit is one all the same.
		_ = db.Write(ctx, func(tx *store.Tx) error {
			_, err := tx.Exec(`UPDATE cache.unit SET used = ? WHERE key IN (SELECT value FROM json_each(?))`, now.Unix(), string(in))
			return err
		})
	}
	return out, nil
}

// KeepUnits keeps each unit of ask, which has just passed in the run r,
// under its key, in ask's order. One given the key it was asked about with
// is kept only if its files still come to it. The passes not reused for
// UnitsKeptFor are dropped as these are kept.
func KeepUnits(ctx context.Context, db *store.DB, r Run, ask UnitAsk, now time.Time) ([]UnitKept, error) {
	keys, whys, err := unitKeys(r.Record, ask)
	if err != nil {
		return nil, err
	}
	type entry struct {
		Key   string          `json:"key"`
		ID    string          `json:"id"`
		Value json.RawMessage `json:"value,omitempty"`
	}
	out := make([]UnitKept, len(ask.Units))
	var keep []entry
	counted := map[string]bool{}
	for i, u := range ask.Units {
		out[i] = UnitKept{ID: u.ID, Key: keys[i], Why: whys[i]}
		switch {
		case keys[i] == "":
		case u.Key != "" && u.Key != keys[i]:
			out[i].Why = "its files changed while it ran, so what passed isn't what's there now"
		case len(u.Value) > UnitValueMax:
			out[i].Why = fmt.Sprintf("its value is %s, and a unit's is kept up to %s", SizeSaid(int64(len(u.Value))), SizeSaid(UnitValueMax))
		case len(u.Value) > 0 && !json.Valid(u.Value):
			out[i].Why = "its value isn't JSON"
		default:
			out[i].Kept = true
			keep = append(keep, entry{Key: keys[i], ID: u.ID, Value: u.Value})
			if !u.Aside {
				counted[u.ID] = true
			}
		}
	}
	if len(keep) == 0 {
		return out, nil
	}
	in, err := json.Marshal(keep)
	if err != nil {
		return nil, err
	}
	// One statement for them all: a statement is a trip to the daemon. The
	// same key is the same pass, so the one kept last is as good.
	err = db.Write(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(`
			INSERT INTO cache.unit (key, id, repo, origin, ran, used, value)
			SELECT e.value ->> '$.key', e.value ->> '$.id', ?, ?, ?, ?, e.value -> '$.value'
			FROM json_each(?) AS e WHERE true
			ON CONFLICT (key) DO UPDATE SET id = excluded.id, repo = excluded.repo, origin = excluded.origin,
				ran = excluded.ran, used = excluded.used, value = excluded.value`,
			r.Repo, r.NRef(), now.Unix(), now.Unix(), string(in)); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM cache.unit WHERE used < ?`, now.Add(-UnitsKeptFor).Unix())
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("keeping %d units: %w", len(keep), err)
	}
	return out, noteUnits(r.Path, UnitCount{Kept: len(counted)})
}

// UnitsKept is how many units' passes are kept.
func UnitsKept(ctx context.Context, db *store.DB) (n int, err error) {
	err = db.Read(ctx, func(tx *store.Tx) error {
		return tx.QueryRow(`SELECT count(*) FROM cache.unit`).Scan(&n)
	})
	return n, err
}

// ClearUnits drops every unit's pass, and says how many there were: each
// is run the next time.
func ClearUnits(ctx context.Context, db *store.DB) (n int, err error) {
	err = db.Write(ctx, func(tx *store.Tx) error {
		res, err := tx.Exec(`DELETE FROM cache.unit`)
		if err != nil {
			return err
		}
		dropped, err := res.RowsAffected()
		n = int(dropped)
		return err
	})
	return n, err
}

// noteUnits adds c to what the run in dir has asked and kept: a line each
// time, as a runner's workers ask at once.
func noteUnits(dir string, c UnitCount) error {
	if c == (UnitCount{}) {
		return nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, unitsFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// unitsOf is what the run in dir's units came to, nil where it asked
// about none.
func unitsOf(dir string) *UnitCount {
	f, err := os.Open(filepath.Join(dir, unitsFile))
	if err != nil {
		return nil
	}
	defer f.Close()
	var total UnitCount
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var c UnitCount
		if json.Unmarshal(sc.Bytes(), &c) == nil {
			total.Asked += c.Asked
			total.Reused += c.Reused
			total.Kept += c.Kept
		}
	}
	if total == (UnitCount{}) {
		return nil
	}
	return &total
}

// recipeCommand is the command r's recipe runs, without the args it was
// asked for with: they pick which units are run, and a unit's pass is the
// same whichever were.
func recipeCommand(r Record) string {
	if len(r.Args) == 0 {
		return r.Command
	}
	return strings.TrimSuffix(r.Command, " "+ArgsSaid(r.Args))
}

// unitKeys is each of ask's units' key, in the run r: "" with why where it
// has none. A key says the repo, where in it the run runs, its recipe's
// command, the salts, the unit, and each of its files as git would name
// its contents, by its path from the top of the repo.
func unitKeys(r Record, ask UnitAsk) (keys, whys []string, err error) {
	for _, u := range ask.Units {
		if strings.TrimSpace(u.ID) == "" {
			return nil, nil, errors.New("a unit has no id")
		}
		for _, i := range u.Inputs {
			if i < 0 || i >= len(ask.Files) {
				return nil, nil, fmt.Errorf("%s names file %d, and there are %d", u.ID, i, len(ask.Files))
			}
		}
	}
	g, err := unitTree(r.Dir)
	if err != nil {
		return nil, nil, err
	}
	// Each file once: its name from the top, and what it is.
	names := make([]string, len(ask.Files))
	what := make([]string, len(ask.Files))
	used := make([]bool, len(ask.Files))
	for _, u := range ask.Units {
		for _, i := range u.Inputs {
			used[i] = true
		}
	}
	for i, f := range ask.Files {
		if !used[i] {
			continue
		}
		name, ok := g.name(f)
		if !ok {
			continue
		}
		names[i] = name
		if what[i], err = g.what(name); err != nil {
			return nil, nil, err
		}
	}
	keys, whys = make([]string, len(ask.Units)), make([]string, len(ask.Units))
	command := recipeCommand(r)
	for n, u := range ask.Units {
		files := map[string]string{}
		for _, i := range u.Inputs {
			if names[i] == "" {
				whys[n] = fmt.Sprintf("%s isn't in the repo, so its key can't say what it is", ask.Files[i])
				break
			}
			files[names[i]] = what[i]
		}
		if whys[n] != "" {
			continue
		}
		h := sha256.New()
		fmt.Fprintf(h, "%s\nrepo %q\nat %q\ncommand %q\nsalt %q\nunit %q\nsalt %q\n", unitKeyVersion, r.Repo, g.prefix, command, ask.Salt, u.ID, u.Salt)
		for _, name := range slices.Sorted(mapKeys(files)) {
			fmt.Fprintf(h, "file %q %s\n", name, files[name])
		}
		keys[n] = hex.EncodeToString(h.Sum(nil))[:32]
	}
	return keys, whys, nil
}

// unitGit is a worktree as units' files are read in it: what git has of
// each file, and which of those have changed since.
type unitGit struct {
	// dir is where the run runs, top the top of its worktree, both with
	// links followed, and prefix dir from top, slashed ("" at the top).
	dir, top, prefix string
	// sha256 is whether the repo names contents by SHA-256, not SHA-1.
	sha256 bool
	// has is each file git has, by its name from top: its mode and its
	// contents' name. changed are those that aren't as git has them.
	has     map[string]string
	changed map[string]bool
}

// unitTree reads the worktree dir is in.
func unitTree(dir string) (*unitGit, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	said, err := gitIn(real, "rev-parse", "--show-toplevel", "--show-prefix", "--show-object-format")
	if err != nil {
		return nil, fmt.Errorf("a unit's files are read through git, and %s isn't in a git repo", dir)
	}
	lines := strings.Split(strings.TrimRight(string(said), "\n"), "\n")
	if len(lines) != 3 {
		return nil, fmt.Errorf("git rev-parse said %q of %s", said, dir)
	}
	g := &unitGit{dir: real, top: lines[0], prefix: strings.TrimSuffix(lines[1], "/"), sha256: lines[2] == "sha256", has: map[string]string{}, changed: map[string]bool{}}
	if top, err := filepath.EvalSymlinks(g.top); err == nil {
		g.top = top
	}
	listed, err := gitIn(g.top, "ls-files", "-z", "-s")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(listed), "\x00") {
		meta, name, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta) // mode blob stage
		if !ok || len(f) < 3 {
			continue
		}
		if f[2] != "0" {
			g.changed[name] = true // in a merge: read as it is
			continue
		}
		g.has[name] = f[0] + " " + f[1]
	}
	// What isn't as git has it, or may not be: read as it is now. git says
	// a file whose times have changed, without reading it, which is only
	// one more to read.
	differs, err := gitIn(g.top, "diff-files", "--name-only", "-z")
	if err != nil {
		return nil, err
	}
	for _, name := range strings.Split(string(differs), "\x00") {
		if name != "" {
			g.changed[name] = true
		}
	}
	return g, nil
}

// name is the file a client named, by its path from the top of the
// worktree, slashed: false where it's outside it. A path that isn't whole
// is from where the run runs.
func (g *unitGit) name(file string) (string, bool) {
	if file == "" {
		return "", false
	}
	p := filepath.FromSlash(file)
	if !filepath.IsAbs(p) {
		p = filepath.Join(g.dir, p)
	}
	for _, at := range []string{p, linksFollowed(p)} {
		rel, err := filepath.Rel(g.top, at)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel), true
		}
	}
	return "", false
}

// linksFollowed is p with the links in its folder's path followed (/tmp is
// one, on a Mac), and not one at p itself, which is what's named.
func linksFollowed(p string) string {
	dir, err := filepath.EvalSymlinks(filepath.Dir(p))
	if err != nil {
		return p
	}
	return filepath.Join(dir, filepath.Base(p))
}

// what is the file at name as a key says it: its mode and its contents'
// name, both as git has them, so a file comes to the same whether it's
// committed or not. One git has, unchanged, isn't read.
func (g *unitGit) what(name string) (string, error) {
	if has, ok := g.has[name]; ok && !g.changed[name] {
		return has, nil
	}
	p := filepath.Join(g.top, filepath.FromSlash(name))
	fi, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "absent", nil
	case err != nil:
		return "", err
	case fi.IsDir():
		return "folder", nil
	case fi.Mode()&fs.ModeSymlink != 0:
		to, err := os.Readlink(p)
		if err != nil {
			return "", err
		}
		h := g.blob(int64(len(to)))
		_, _ = io.WriteString(h, to)
		return "120000 " + hex.EncodeToString(h.Sum(nil)), nil
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := g.blob(fi.Size())
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	mode := "100644"
	if fi.Mode()&0o111 != 0 {
		mode = "100755"
	}
	return mode + " " + hex.EncodeToString(h.Sum(nil)), nil
}

// blob is a hash begun as git begins a file's: its kind and size first.
func (g *unitGit) blob(size int64) hash.Hash {
	var h hash.Hash = sha1.New() //nolint:gosec // as git names contents
	if g.sha256 {
		h = sha256.New()
	}
	fmt.Fprintf(h, "blob %d\x00", size)
	return h
}
