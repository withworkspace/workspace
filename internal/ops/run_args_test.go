package ops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withworkspace/workspace/internal/mission"
	"github.com/withworkspace/workspace/internal/runs"
)

// argsFixture is needsFixture's capsule, committed, with tasks to give
// args to: echo prints each arg it's given on a line of its own; build is
// cached, and its args fresh, unsaid; built is cached with its args kept
// (args = "cached"); cover is run after build; need is the script a check
// runs, which passes only when it's given args.
func argsFixture(t *testing.T) (*Workspace, string) {
	t.Helper()
	w, front := needsFixture(t)
	hooked(t)
	write(t, filepath.Join(front, "ws.repo.toml"), `
[run.task.echo]
command = "printf '[%s]\\n'"

[run.task.build]
command = "mkdir -p dist && cat src/a.txt > dist/out.txt && echo built"
inputs = ["src"]
outputs = ["dist"]

[run.task.built]
command = "mkdir -p dist && cat src/a.txt > dist/out.txt && echo built"
inputs = ["src"]
outputs = ["dist"]
args = "cached"

[run.task.cover]
command = "cat dist/out.txt && echo cover"
inputs = ["src"]
after = ["build"]

[run.task.slow]
command = "sleep 30; echo slow"

[run.task.need]
command = "sh need.sh"
inputs = ["need.sh"]
args = "cached"

[run.service.db]
command = "sleep 300"
`)
	write(t, filepath.Join(front, "need.sh"), "[ $# -gt 0 ] || { echo 'no args'; exit 1; }\n[ \"$1\" = sleep ] && sleep 30\necho \"args: $*\"\n")
	write(t, filepath.Join(front, ".gitignore"), "dist/\n")
	write(t, filepath.Join(front, "src", "a.txt"), "one\n")
	gitAt(t, front, "init", "-q")
	gitAt(t, front, "add", "-A")
	gitAt(t, front, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "first")
	return w, front
}

// ranWith asks for recipe with args in the fixture's capsule and waits for
// it to end.
func ranWith(t *testing.T, w *Workspace, front, recipe string, args ...string) (RunUp, runs.Run) {
	t.Helper()
	a := runAsk(front, recipe)
	a.Args = args
	up, err := w.StartRun(a)
	if err != nil {
		t.Fatalf("%s %q: %v", recipe, args, err)
	}
	r, ended, err := w.runStore().WaitEnd(up.Run, 20*time.Second, nil)
	if err != nil || !ended {
		t.Fatalf("%s %q didn't end: %v", recipe, args, err)
	}
	return up, r
}

// A task's args are put after its command, each quoted for the shell: one
// with spaces, quotes or nothing in it is still one word, as it was said.
func TestStartRun_ArgsArePutAfterTheCommandQuoted(t *testing.T) {
	w, front := argsFixture(t)
	args := []string{"two words", `it's "quoted"`, "-run", "", "$HOME", "{a,b}", "a;b"}
	_, r := ranWith(t, w, front, "echo", args...)
	if !r.Passed() {
		t.Fatalf("echo: %s\n%s", r.Result(), r.Tail(20))
	}
	want := "[two words]\n[it's \"quoted\"]\n[-run]\n[]\n[$HOME]\n[{a,b}]\n[a;b]"
	if got := r.Tail(20); got != want {
		t.Errorf("it printed:\n%s\nwant:\n%s", got, want)
	}
	if want := `printf '[%s]\n' 'two words' 'it'\''s "quoted"' -run '' '$HOME' '{a,b}' 'a;b'`; r.Command != want {
		t.Errorf("its command = %s\nwant %s", r.Command, want)
	}
	if strings.Join(r.Args, "|") != strings.Join(args, "|") || len(r.Args) != len(args) {
		t.Errorf("its args = %q", r.Args)
	}
}

// By default a cached task given args is always run, the same args or
// others, and no pass of it is kept: what its args point at isn't among
// its inputs. A run with none is cached as ever, and isn't any of theirs.
func TestStartRun_ArgsFreshAreAlwaysRun(t *testing.T) {
	w, front := argsFixture(t)
	for i, args := range [][]string{{"a"}, {"a"}, {"b"}} {
		up, r := ranWith(t, w, front, "build", args...)
		switch {
		case !r.Passed():
			t.Fatalf("build %q: %s", args, r.Result())
		case r.Reused != nil:
			t.Errorf("build %q (#%d) was reused from %s", args, i+1, r.Reused.From)
		case r.Key != "" || r.Kept != "":
			t.Errorf("build %q was keyed %q, kept %q", args, r.Key, r.Kept)
		case !strings.Contains(strings.Join(up.Notes, " "), `build is given args, so it's run, and its pass isn't kept: args = "cached"`):
			t.Errorf("build %q: notes %q", args, up.Notes)
		case r.Tail(1) != "built "+args[0]:
			t.Errorf("build %q printed %q", args, r.Tail(1))
		}
	}
	_, plain := ranWith(t, w, front, "build")
	if plain.Reused != nil || plain.Kept == "" {
		t.Fatalf("build with no args, after runs with: reused %+v, kept %q", plain.Reused, plain.Kept)
	}
	if _, again := ranWith(t, w, front, "build"); again.Reused == nil || again.Reused.From != plain.NRef() {
		t.Errorf("build with no args again: reused %+v, want from %s", again.Reused, plain.NRef())
	}
	if _, r := ranWith(t, w, front, "build", "a"); r.Reused != nil {
		t.Errorf("build a, with a pass of build kept: reused from %s", r.Reused.From)
	}
}

// With args = "cached", a run with args is keyed with them and kept: the
// same args reuse its pass, others are run, and a run with none is neither.
func TestStartRun_ArgsCachedAreKeyedWithThem(t *testing.T) {
	w, front := argsFixture(t)
	_, first := ranWith(t, w, front, "built", "-v", "two words")
	if !first.Passed() || first.Reused != nil || first.Kept == "" {
		t.Fatalf("built -v 'two words': %s, reused %+v, kept %q", first.Result(), first.Reused, first.Kept)
	}
	_, same := ranWith(t, w, front, "built", "-v", "two words")
	if same.Reused == nil || same.Reused.From != first.NRef() || strings.Join(same.Args, "|") != "-v|two words" {
		t.Errorf("the same args again: reused %+v, args %q", same.Reused, same.Args)
	}
	if _, other := ranWith(t, w, front, "built", "-v", "two", "words"); other.Reused != nil || other.Kept == "" || other.Kept == first.Kept {
		t.Errorf("other args (the same words, split otherwise): reused %+v, kept %q (first %q)", other.Reused, other.Kept, first.Kept)
	}
	_, plain := ranWith(t, w, front, "built")
	if plain.Reused != nil || plain.Kept == "" || plain.Kept == first.Kept {
		t.Errorf("no args: reused %+v, kept %q", plain.Reused, plain.Kept)
	}
	if _, again := ranWith(t, w, front, "built", "-v", "two words"); again.Reused == nil || again.Reused.From != first.NRef() {
		t.Errorf("the first args, after a run with none: reused %+v", again.Reused)
	}
}

// A task asked for while it runs with other args (or none) is a run of its
// own beside it; with the same args, it's that run, joined.
func TestStartRun_ArgsAreJoinedOnlyByTheSameArgs(t *testing.T) {
	w, front := argsFixture(t)
	ask := func(args ...string) RunUp {
		t.Helper()
		a := runAsk(front, "slow")
		a.Args = args
		a.Owner = runs.Owner{Kind: runs.ByMission, Mission: "cache"}
		up, err := w.StartRun(a)
		if err != nil {
			t.Fatalf("slow %q: %v", args, err)
		}
		return up
	}
	first := ask("-run", "X")
	if !first.Started || first.Run.Name != "slow" {
		t.Fatalf("slow -run X: started %v, %s", first.Started, first.Run.Name)
	}
	same := ask("-run", "X")
	if same.Started || same.Run.Ref() != first.Run.Ref() || same.Run.N != first.Run.N {
		t.Errorf("the same args: started %v, %s#%d, want %s joined", same.Started, same.Run.Ref(), same.Run.N, first.Run.NRef())
	}
	other := ask("-run", "Y")
	if !other.Started || other.Run.Name != "slow-2" || strings.Join(other.Run.Args, " ") != "-run Y" {
		t.Errorf("other args: started %v, %s %q, want slow-2 started", other.Started, other.Run.Name, other.Run.Args)
	}
	plain := ask()
	if !plain.Started || plain.Run.Name != "slow-3" || len(plain.Run.Args) != 0 {
		t.Errorf("no args: started %v, %s %q, want slow-3 started", plain.Started, plain.Run.Name, plain.Run.Args)
	}
	if again := ask(); again.Started || again.Run.Ref() != plain.Run.Ref() {
		t.Errorf("no args again: started %v, %s, want %s joined", again.Started, again.Run.Ref(), plain.Run.Ref())
	}

	// The store's own join, for two ws asking at the same moment: the same.
	store := w.runStore()
	st := runs.Start{Name: "slow", Type: runs.Task, Repo: "frontend", Worktree: "cache", Dir: front, Recipe: "slow",
		Command: runs.WithArgs("sleep 30", []string{"-run", "Y"}), Args: []string{"-run", "Y"}, Owner: runs.Owner{Kind: runs.ByNone}}
	if r, started, err := store.Ensure(st, time.Now()); err != nil || started || r.Ref() != other.Run.Ref() {
		t.Errorf("Ensure with slow-2's args: %s, started %v, %v", r.Ref(), started, err)
	}
	st.Args, st.Command = []string{"-run", "Z"}, runs.WithArgs("sleep 30", []string{"-run", "Z"})
	if r, started, err := store.Ensure(st, time.Now()); err != nil || !started || r.Name != "slow-4" {
		t.Errorf("Ensure with other args: %s, started %v, %v", r.Name, started, err)
	}
}

// What a task is run after is run without its args: they're its own
// command's. A pass of the after with none is reused for it.
func TestStartRun_ArgsGoToTheNamedTaskNotItsAfters(t *testing.T) {
	w, front := argsFixture(t)
	// The wrapper runs build as ws run cache after does, which loads the
	// workspace from where it runs.
	write(t, filepath.Join(w.WS().Root, "ws.toml"), "[workspace]\norg = \"acme\"\n\n[repos.frontend]\n[repos.backend]\n")
	_, cover := ranWith(t, w, front, "cover", "-run", "X")
	log := cover.Tail(20)
	if !cover.Passed() || !strings.Contains(log, "ws: build first (build.cache.frontend#1)") || !strings.HasSuffix(log, "cover -run X") {
		t.Fatalf("cover -run X: %s\n%s", cover.Result(), log)
	}
	if strings.Contains(log, "built -run") || !strings.Contains(log, "\nbuilt\n") {
		t.Errorf("build was given cover's args:\n%s", log)
	}
	build, err := w.runStore().Find("build", "frontend", "cache")
	if err != nil {
		t.Fatal(err)
	}
	if len(build.Args) != 0 || build.Command != "mkdir -p dist && cat src/a.txt > dist/out.txt && echo built" || build.Kept == "" {
		t.Errorf("build, run for cover: args %q, command %q, kept %q", build.Args, build.Command, build.Kept)
	}
	// build's pass with no args is kept, so it's what cover's after is.
	_, again := ranWith(t, w, front, "cover", "-run", "Y")
	if log := again.Tail(20); !strings.Contains(log, "build.cache.frontend#2 passed, reused from build.cache.frontend#1") || !strings.HasSuffix(log, "cover -run Y") {
		t.Errorf("cover -run Y, with build's pass kept:\n%s", log)
	}
}

// A service takes no args: asked for with some, it's refused, and nothing
// is started.
func TestStartRun_AServiceGivenArgsIsRefused(t *testing.T) {
	w, front := argsFixture(t)
	a := runAsk(front, "db")
	a.Args = []string{"--verbose"}
	_, err := w.StartRun(a)
	var no *Refused
	if !errors.As(err, &no) || no.Code != "service-args" || !strings.Contains(err.Error(), "db is a service, and services take no args") {
		t.Fatalf("db --verbose: %v", err)
	}
	if refs := refsOf(w); refs != "" {
		t.Errorf("running: %s", refs)
	}
	cmd := RunAsk{Repo: "frontend", Worktree: "cache", Dir: front, Command: "true", Args: []string{"x"}, Owner: runs.Owner{Kind: runs.ByNone}}
	if _, err := w.StartRun(cmd); err == nil {
		t.Errorf("a command with args: no error")
	}
}

// A pass of a task with args is never a check's pass, even at the same
// inputs and with args = "cached": a check of the recipe with none runs it,
// and doesn't join a run with args that's going. A check of it with args
// runs it with those, and its evidence names them.
func TestChecks_APassWithArgsIsntTheChecks(t *testing.T) {
	w, front := argsFixture(t)
	if _, r := ranWith(t, w, front, "need", "ok"); !r.Passed() || r.Kept == "" {
		t.Fatalf("need ok: %s, kept %q\n%s", r.Result(), r.Kept, r.Tail(5))
	}
	check := func(command string) mission.CheckResult {
		t.Helper()
		c := mission.Check{Text: "`" + command + "` passes", Command: command, Expect: mission.CheckPasses}
		return w.runCheckTask("frontend/cache", front, c, os.Environ(), runs.CheckOf{Mission: "cache", Step: 1, N: 1}, time.Minute, checkHooks{})
	}

	plain := check("ws run need")
	if plain.Result != mission.CheckUnmet || strings.Contains(plain.Evidence, "reused") || !strings.Contains(plain.Evidence, "no args") {
		t.Errorf("ws run need, with need ok's pass kept: %s (%s)", plain.Result, plain.Evidence)
	}

	// need is running with args: the check's is a run of its own, beside
	// it, not that one joined.
	sleeping := runAsk(front, "need")
	sleeping.Args = []string{"sleep"}
	going, err := w.StartRun(sleeping)
	if err != nil {
		t.Fatal(err)
	}
	if r := check("ws run need"); r.Result != mission.CheckUnmet || r.Run == going.Run.NRef() || !strings.HasPrefix(r.Run, "need-2.") {
		t.Errorf("ws run need, with need sleep going (%s): the check's run is %s (%s: %s)", going.Run.NRef(), r.Run, r.Result, r.Evidence)
	}

	withArgs := check("ws run need -- ok")
	if withArgs.Result != mission.CheckMet || !strings.Contains(withArgs.Evidence, "with args ok") || !strings.Contains(withArgs.Evidence, "reused") {
		t.Errorf("ws run need -- ok: %s (%s)", withArgs.Result, withArgs.Evidence)
	}
	spaced := check(`ws run need -- "two words" it\'s`)
	if spaced.Result != mission.CheckMet || !strings.Contains(spaced.Evidence, `with args 'two words' 'it'\''s'`) || !strings.Contains(spaced.Evidence, "args: two words it's") {
		t.Errorf("ws run need -- \"two words\" it\\'s: %s (%s)", spaced.Result, spaced.Evidence)
	}
}

// Run again and Run fresh, on a mission's page (RunRecipe) or the Files
// and Runs pages (RunIn), give the run's own args back: what's started
// is asked for as the run it came from was. Run again on a cached task's
// pass with args is reused from it; Run fresh runs it, with them.
func TestRunAgain_KeepsTheArgsOfTheRunItCameFrom(t *testing.T) {
	w, front := argsFixture(t)
	old := RunUpWait
	RunUpWait = 100 * time.Millisecond
	t.Cleanup(func() { RunUpWait = old })
	ended := func(r runs.Run, err error) runs.Run {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		r, done, err := w.runStore().WaitEnd(r, 20*time.Second, nil)
		if err != nil || !done {
			t.Fatalf("%s didn't end: %v", r.NRef(), err)
		}
		return r
	}
	same := func(what string, r, from runs.Run) {
		t.Helper()
		if !runs.SameArgs(r.Args, from.Args) || r.Command != from.Command {
			t.Errorf("%s: args %q, command %s; want those of %s: %q, %s", what, r.Args, r.Command, from.NRef(), from.Args, from.Command)
		}
	}
	_, first := ranWith(t, w, front, "built", "-v", "two words")
	if !first.Passed() || first.Kept == "" {
		t.Fatalf("built -v 'two words': %s, kept %q", first.Result(), first.Kept)
	}

	// From the Work tab: Run again is reused from it, Run fresh runs it.
	again := ended(w.RunRecipe("cache", "frontend", "cache", "built", first.Args, false, AsYou))
	same("Run again on the Work tab", again, first)
	if again.Reused == nil || again.Reused.From != first.NRef() {
		t.Errorf("Run again on the Work tab: reused %+v, want from %s", again.Reused, first.NRef())
	}
	fresh := ended(w.RunRecipe("cache", "frontend", "cache", "built", again.Args, true, AsYou))
	same("Run fresh on the Work tab", fresh, again)
	if fresh.Reused != nil || !fresh.Passed() || fresh.Kept != first.Kept {
		t.Errorf("Run fresh on the Work tab: reused %+v, %s, kept %q (want %q)", fresh.Reused, fresh.Result(), fresh.Kept, first.Kept)
	}

	// From the Files and Runs pages: the same, asked of the capsule.
	again = ended(w.RunIn("frontend", "cache", "built", fresh.Args, false, AsYou))
	same("Run again on the Runs page", again, fresh)
	if again.Reused == nil || again.Reused.From != fresh.NRef() {
		t.Errorf("Run again on the Runs page: reused %+v, want from %s", again.Reused, fresh.NRef())
	}
	fresh = ended(w.RunIn("frontend", "cache", "built", again.Args, true, AsYou))
	same("Run fresh on the Runs page", fresh, again)
	if fresh.Reused != nil || !fresh.Passed() {
		t.Errorf("Run fresh on the Runs page: reused %+v, %s", fresh.Reused, fresh.Result())
	}

	// A task whose args are fresh is run again with them, printing them.
	_, said := ranWith(t, w, front, "echo", "two words", `it's`)
	again = ended(w.RunIn("frontend", "cache", "echo", said.Args, false, AsYou))
	same("Run again of echo", again, said)
	if again.Tail(5) != "[two words]\n[it's]" {
		t.Errorf("echo run again printed %q", again.Tail(5))
	}
}
