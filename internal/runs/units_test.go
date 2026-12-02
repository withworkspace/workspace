package runs

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/store/storetest"
)

// unitRun is a task that ran in dir, as the capsule worktree of demo: the
// run a client asks about its units from.
func unitRun(t *testing.T, s Store, dir, worktree string, o Start) Run {
	t.Helper()
	o.Name, o.Type, o.Repo, o.Worktree, o.Dir = "test", Task, "demo", worktree, dir
	if o.Command == "" {
		o.Command = "true"
	}
	o.Recipe, o.Owner, o.TTL, o.By = "test", Owner{Kind: ByNone}, time.Hour, "you"
	r, err := s.Start(o, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return ended(t, s, r)
}

// capsuleOf is another worktree of the repo at dir, as a second capsule is.
func capsuleOf(t *testing.T, dir, name string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), name)
	git(t, dir, "worktree", "add", "-q", "-b", name, to)
	return to
}

func commitAll(t *testing.T, dir string) {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-qm", "more")
}

// oneUnit asks about, or keeps, the test of a.ts: it reads a.ts and its
// own file.
func oneUnit(key string) UnitAsk {
	return UnitAsk{
		Salt:  "client 1",
		Files: []string{"src/a.ts", "src/a.test.ts", "src/b.ts"},
		Units: []UnitIn{{ID: "src/a.test.ts", Inputs: []int{0, 1}, Key: key, Value: json.RawMessage(`{"tests":3}`)}},
	}
}

func lookUp(t *testing.T, s Store, r Run, ask UnitAsk) UnitFound {
	t.Helper()
	found, err := LookUpUnits(context.Background(), storetest.Own(t, s.Root), r, ask, time.Now())
	if err != nil || len(found) != 1 {
		t.Fatalf("lookup: %v, %d answers", err, len(found))
	}
	return found[0]
}

func keep(t *testing.T, s Store, r Run, ask UnitAsk) UnitKept {
	t.Helper()
	kept, err := KeepUnits(context.Background(), storetest.Own(t, s.Root), r, ask, time.Now())
	if err != nil || len(kept) != 1 {
		t.Fatalf("keep: %v, %d answers", err, len(kept))
	}
	return kept[0]
}

var unitFiles = map[string]string{"src/a.ts": "a", "src/a.test.ts": "test a", "src/b.ts": "b"}

func TestAUnitsPassInOneCapsuleIsAHitInAnotherWithTheSameFiles(t *testing.T) {
	s, _ := setup(t)
	ground := gitRepo(t, unitFiles)
	feat := capsuleOf(t, ground, "feat")

	first := unitRun(t, s, ground, ".ground", Start{})
	asked := lookUp(t, s, first, oneUnit(""))
	if asked.Hit || asked.Key == "" {
		t.Fatalf("before anything's kept: %+v", asked)
	}
	if k := keep(t, s, first, oneUnit(asked.Key)); !k.Kept || k.Key != asked.Key {
		t.Fatalf("kept = %+v", k)
	}

	// Another capsule, with a file changed that the unit doesn't read.
	writeFile(t, filepath.Join(feat, "src/b.ts"), "b, changed")
	second := unitRun(t, s, feat, "feat", Start{})
	hit := lookUp(t, s, second, oneUnit(""))
	if !hit.Hit || hit.Key != asked.Key || string(hit.Value) != `{"tests":3}` || hit.From != "test.ground.demo#1" {
		t.Fatalf("in another capsule = %+v: the pass kept, with its value and the run it passed in", hit)
	}

	// A file it does read, changed there: a miss, under another key.
	writeFile(t, filepath.Join(feat, "src/a.ts"), "a, changed")
	miss := lookUp(t, s, unitRun(t, s, feat, "feat", Start{}), oneUnit(""))
	if miss.Hit || miss.Key == asked.Key || miss.Key == "" {
		t.Fatalf("with a.ts changed = %+v", miss)
	}
}

func TestAFileComesToTheSameCommittedOrNot(t *testing.T) {
	s, _ := setup(t)
	ground := gitRepo(t, unitFiles)
	feat := capsuleOf(t, ground, "feat")

	// Changed and not committed in one, the same change committed in the
	// other: an agent's tests before and after its commit.
	writeFile(t, filepath.Join(ground, "src/a.ts"), "a, edited")
	writeFile(t, filepath.Join(feat, "src/a.ts"), "a, edited")
	commitAll(t, feat)

	dirty := lookUp(t, s, unitRun(t, s, ground, ".ground", Start{}), oneUnit(""))
	committed := lookUp(t, s, unitRun(t, s, feat, "feat", Start{}), oneUnit(""))
	if dirty.Key == "" || dirty.Key != committed.Key {
		t.Fatalf("keys %q and %q: the same contents are the same key", dirty.Key, committed.Key)
	}

	// A new file git doesn't have yet is read as it is, too.
	ask := oneUnit("")
	ask.Files, ask.Units[0].Inputs = append(ask.Files, "src/new.ts"), []int{0, 1, 3}
	writeFile(t, filepath.Join(ground, "src/new.ts"), "new")
	writeFile(t, filepath.Join(feat, "src/new.ts"), "new")
	commitAll(t, feat)
	a := lookUp(t, s, unitRun(t, s, ground, ".ground", Start{}), ask)
	b := lookUp(t, s, unitRun(t, s, feat, "feat", Start{}), ask)
	if a.Key == "" || a.Key != b.Key || a.Key == dirty.Key {
		t.Fatalf("with a new file: %q and %q (without it %q)", a.Key, b.Key, dirty.Key)
	}
}

func TestAUnitWhoseFilesChangedWhileItRanIsNotKept(t *testing.T) {
	s, _ := setup(t)
	dir := gitRepo(t, unitFiles)
	r := unitRun(t, s, dir, "feat", Start{})
	asked := lookUp(t, s, r, oneUnit(""))

	writeFile(t, filepath.Join(dir, "src/a.ts"), "a, edited as the tests ran")
	k := keep(t, s, r, oneUnit(asked.Key))
	if k.Kept || !strings.Contains(k.Why, "changed while it ran") {
		t.Fatalf("kept = %+v: what passed isn't what's there now", k)
	}
	if again := lookUp(t, s, r, oneUnit("")); again.Hit {
		t.Fatalf("a pass was kept for files the unit never ran with: %+v", again)
	}

	// One kept without a key (its inputs found by running it) is kept
	// under what its files come to now.
	if k := keep(t, s, r, oneUnit("")); !k.Kept {
		t.Fatalf("kept = %+v", k)
	}
	if again := lookUp(t, s, r, oneUnit("")); !again.Hit {
		t.Fatalf("after it's kept = %+v", again)
	}
}

func TestWhatAUnitsKeyHasBesidesItsFiles(t *testing.T) {
	s, _ := setup(t)
	dir := gitRepo(t, unitFiles)
	base := lookUp(t, s, unitRun(t, s, dir, "feat", Start{Command: "vitest run"}), oneUnit("")).Key

	// The args a recipe was asked for with pick which units run: a unit's
	// pass is the same whichever were.
	args := []string{"src/a.test.ts", "-t", "one of them"}
	if got := lookUp(t, s, unitRun(t, s, dir, "feat", Start{Command: WithArgs("vitest run", args), Args: args}), oneUnit("")).Key; got != base {
		t.Errorf("with args the key is %q, not %q", got, base)
	}
	// Its recipe's command, the client's salt, the unit's own and its id
	// are each in it.
	if got := lookUp(t, s, unitRun(t, s, dir, "feat", Start{Command: "vitest run --mode ci"}), oneUnit("")).Key; got == base {
		t.Error("another command, the same key")
	}
	r := unitRun(t, s, dir, "feat", Start{Command: "vitest run"})
	for name, change := range map[string]func(*UnitAsk){
		"the client's salt": func(a *UnitAsk) { a.Salt = "client 2" },
		"the unit's salt":   func(a *UnitAsk) { a.Units[0].Salt = "jsdom" },
		"the unit's id":     func(a *UnitAsk) { a.Units[0].ID = "src/other.test.ts" },
	} {
		ask := oneUnit("")
		change(&ask)
		if got := lookUp(t, s, r, ask).Key; got == base || got == "" {
			t.Errorf("%s changed, and the key is %q (was %q)", name, got, base)
		}
	}
	// A file named whole is the file named from where the run runs.
	ask := oneUnit("")
	ask.Files[0] = filepath.Join(dir, "src", "a.ts")
	if got := lookUp(t, s, r, ask).Key; got != base {
		t.Errorf("a.ts by its whole path: %q, not %q", got, base)
	}
	// Where in the repo the run runs is in it, and the files are still
	// the repo's: from src, a.ts is a.ts.
	sub := oneUnit("")
	sub.Files = []string{"a.ts", "a.test.ts", "b.ts"}
	inSrc := lookUp(t, s, unitRun(t, s, filepath.Join(dir, "src"), "feat", Start{Command: "vitest run"}), sub)
	if inSrc.Key == "" || inSrc.Key == base {
		t.Errorf("run from src: %+v", inSrc)
	}
}

func TestAUnitThatReadsAFileOutsideTheRepoHasNoKey(t *testing.T) {
	s, _ := setup(t)
	dir := gitRepo(t, unitFiles)
	r := unitRun(t, s, dir, "feat", Start{})
	ask := oneUnit("")
	ask.Files[0] = filepath.Join(t.TempDir(), "elsewhere.ts")
	got := lookUp(t, s, r, ask)
	if got.Key != "" || got.Hit || !strings.Contains(got.Why, "isn't in the repo") {
		t.Fatalf("found = %+v", got)
	}
	if k := keep(t, s, r, ask); k.Kept || k.Why == "" {
		t.Fatalf("kept = %+v", k)
	}
	// A file that isn't there is part of the key, not a reason for none.
	gone := oneUnit("")
	gone.Files[0] = "src/gone.ts"
	if got := lookUp(t, s, r, gone); got.Key == "" {
		t.Fatalf("with a file that isn't there = %+v", got)
	}
	// A place in files that isn't one is the client's mistake, said.
	bad := oneUnit("")
	bad.Units[0].Inputs = []int{7}
	if _, err := LookUpUnits(context.Background(), storetest.Own(t, s.Root), r, bad, time.Now()); err == nil {
		t.Error("input 7 of 3 files was taken")
	}
}

func TestAFreshRunHasNoHitsAndItsPassesAreKept(t *testing.T) {
	s, _ := setup(t)
	dir := gitRepo(t, unitFiles)
	r := unitRun(t, s, dir, "feat", Start{})
	keep(t, s, r, oneUnit(""))

	fresh := unitRun(t, s, dir, "feat", Start{Fresh: true})
	got := lookUp(t, s, fresh, oneUnit(""))
	if got.Hit || got.Key == "" {
		t.Fatalf("asked fresh = %+v: its key, and no hit", got)
	}
	if k := keep(t, s, fresh, oneUnit(got.Key)); !k.Kept {
		t.Fatalf("kept = %+v", k)
	}
}

func TestARunSaysWhatItsUnitsCameTo(t *testing.T) {
	s, _ := setup(t)
	ctx, db := context.Background(), storetest.Own(t, s.Root)
	dir := gitRepo(t, unitFiles)
	two := UnitAsk{
		Files: []string{"src/a.ts", "src/a.test.ts", "src/b.ts"},
		Units: []UnitIn{{ID: "a", Inputs: []int{0, 1}}, {ID: "b", Inputs: []int{2}}},
	}
	first := unitRun(t, s, dir, "feat", Start{})
	if first.Units != nil {
		t.Fatalf("units = %+v before any were asked about", first.Units)
	}
	if _, err := LookUpUnits(ctx, db, first, two, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := KeepUnits(ctx, db, first, UnitAsk{Files: two.Files, Units: two.Units[:1]}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got, _ := load(first.Path, Procs{}); got.Units == nil || *got.Units != (UnitCount{Asked: 2, Reused: 0, Kept: 1}) {
		t.Fatalf("the first run's units = %+v", got.Units)
	}

	second := unitRun(t, s, dir, "feat", Start{})
	if _, err := LookUpUnits(ctx, db, second, two, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, _ := load(second.Path, Procs{})
	if got.Units == nil || *got.Units != (UnitCount{Asked: 2, Reused: 1}) || got.Units.Ran() != 1 {
		t.Fatalf("the second run's units = %+v: one of two reused", got.Units)
	}
	if n, err := UnitsKept(ctx, db); n != 1 || err != nil {
		t.Errorf("%d kept: %v", n, err)
	}

	// One asked about under two lists of files is one unit, and one asked
	// about only for what's kept with it isn't counted at all.
	third := unitRun(t, s, dir, "feat", Start{})
	lists := UnitAsk{Files: two.Files, Units: []UnitIn{
		{ID: "a", Inputs: []int{0}}, {ID: "a", Inputs: []int{0, 1}},
		{ID: "deps:a", Inputs: []int{1}, Aside: true, Value: json.RawMessage(`{"lists":[["src/a.ts"]]}`)},
	}}
	if _, err := KeepUnits(ctx, db, third, UnitAsk{Files: two.Files, Units: lists.Units[2:]}, time.Now()); err != nil {
		t.Fatal(err)
	}
	found, err := LookUpUnits(ctx, db, third, lists, time.Now())
	if err != nil || found[0].Hit || !found[1].Hit || !found[2].Hit || string(found[2].Value) != `{"lists":[["src/a.ts"]]}` {
		t.Fatalf("found = %+v, %v", found, err)
	}
	if got, _ := load(third.Path, Procs{}); got.Units == nil || *got.Units != (UnitCount{Asked: 1, Reused: 1}) {
		t.Fatalf("the third run's units = %+v: one unit, reused", got.Units)
	}
	if n, err := ClearUnits(ctx, db); n != 2 || err != nil {
		t.Errorf("%d dropped: %v", n, err)
	}
	if n, _ := UnitsKept(ctx, db); n != 0 {
		t.Errorf("%d kept after they were dropped", n)
	}
}

func TestATaskIsGivenItsRunsFolderAndAServiceIsNot(t *testing.T) {
	s, dir := setup(t)
	t.Setenv(UnitsEnv, "/someone/elses")
	r := ended(t, s, task(t, s, dir, "test", `printf '[%s][%s]' "$`+UnitsEnv+`" "$`+UnitsBinEnv+`"`))
	if got := r.Tail(1); got != "["+r.Path+"]["+unitsBin()+"]" || unitsBin() == "" {
		t.Errorf("a task's %s and %s = %s, want its folder %s and this binary", UnitsEnv, UnitsBinEnv, got, r.Path)
	}
	svc := start(t, s, dir, "web", `printf '[%s]\n' "$`+UnitsEnv+`"; sleep 30`, Owner{Kind: ByNone}, time.Hour)
	deadline := time.Now().Add(5 * time.Second)
	for svc.Tail(1) == "" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := svc.Tail(1); got != "[]" {
		t.Errorf("a service's %s = %s, want none", UnitsEnv, got)
	}

	// ws unit finds the run it's asked from by it.
	t.Setenv(UnitsEnv, r.Path)
	if _, from, err := UnitsRun(); err != nil || from.NRef() != r.NRef() {
		t.Errorf("asked from %s: %v", from.NRef(), err)
	}
	t.Setenv(UnitsEnv, svc.Path)
	if _, _, err := UnitsRun(); err == nil {
		t.Error("a service was asked from")
	}
	t.Setenv(UnitsEnv, "")
	if _, _, err := UnitsRun(); err != ErrNoUnitsRun {
		t.Errorf("outside a run: %v", err)
	}
}

func TestPassesNotReusedForLongAreDropped(t *testing.T) {
	s, _ := setup(t)
	ctx, db := context.Background(), storetest.Own(t, s.Root)
	dir := gitRepo(t, unitFiles)
	r := unitRun(t, s, dir, "feat", Start{})
	now := time.Now()
	old := UnitAsk{Files: []string{"src/b.ts"}, Units: []UnitIn{{ID: "old", Inputs: []int{0}}}}
	long := now.Add(-UnitsKeptFor - 48*time.Hour)
	if kept, err := KeepUnits(ctx, db, r, old, long); err != nil || !kept[0].Kept {
		t.Fatalf("kept = %+v, %v", kept, err)
	}
	// Reused since, it's kept on: asked about a day ago, it was marked then.
	lately := UnitAsk{Files: []string{"src/a.ts"}, Units: []UnitIn{{ID: "lately", Inputs: []int{0}}}}
	if _, err := KeepUnits(ctx, db, r, lately, long); err != nil {
		t.Fatal(err)
	}
	if found, err := LookUpUnits(ctx, db, r, lately, now.Add(-24*time.Hour)); err != nil || !found[0].Hit {
		t.Fatalf("found = %+v, %v", found, err)
	}

	keep(t, s, r, oneUnit(""))
	if found, err := LookUpUnits(ctx, db, r, old, now); err != nil || found[0].Hit {
		t.Errorf("the old pass is still kept: %+v, %v", found, err)
	}
	if found, err := LookUpUnits(ctx, db, r, lately, now); err != nil || !found[0].Hit {
		t.Errorf("the one reused a day ago went with it: %+v, %v", found, err)
	}
	if got := lookUp(t, s, r, oneUnit("")); !got.Hit {
		t.Errorf("the one just kept went with it: %+v", got)
	}
}
