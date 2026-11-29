#!/usr/bin/env bash
# Args: tasks run with args after -- (ws run test -- -run TestGreet), cached by them and fresh.
#
# For looking at a task's args where its runs are shown (ws run ls and
# show, the Work tab, the Runs page, a worktree's Runs tab) and at Run
# again and Run fresh keeping them.
#
#   scripts/try.sh up args
#
# It lifts demo/narrow (the mission narrow-the-tests's), whose
# ws.repo.toml has:
#
#   test    go test ./..., cached on the Go files and go.mod, its args
#           kept with it (args = "cached")
#   say     prints each arg it's given on a line of its own; its args
#           are fresh (the default), so a run with them is always run
#
# It runs test plain, then twice with -run TestGreet (run, then reused),
# and say with two args, one with a space and a quote in it. It asks no
# agent anything.
set -euo pipefail

ws="$TRY_WS"
dir="$TRY_DIR"

slug="narrow-the-tests"
"$ws" mission new "Narrow the tests" --brief "## Goal
demo's tests are run narrowed, through ws: a run, a log, and the cache, by its args.

## Context
- Seeded by the workspace repo's scripts/seeds/args.sh, for looking at tasks run with args. Nothing is to change.
" >/dev/null

c=narrow
if [ -d "$dir/repos/demo/$c" ]; then
	echo "$dir already has the capsule demo/$c" >&2
	exit 1
fi
"$ws" WS_MISSION="$slug" lift demo "$c" >/dev/null
capsule="$dir/repos/demo/$c"
cat >>"$capsule/ws.repo.toml" <<'TOML'

[run.task.test]
command = "go test ./..."
inputs = ["**/*.go", "go.mod"]
args = "cached"

[run.task.say]
command = "printf '[%s]\\n'"
TOML
git -C "$capsule" add -A
git -c user.name="ws test" -c user.email="ws-test@example.com" -c commit.gpgsign=false -C "$capsule" commit -q -m "Tests to narrow"

(cd "$capsule" && "$ws" run test >/dev/null 2>&1) || true
(cd "$capsule" && "$ws" run test -- -run TestGreet >/dev/null 2>&1) || true
(cd "$capsule" && "$ws" run test -- -run TestGreet >/dev/null 2>&1) || true
(cd "$capsule" && "$ws" run say -- 'two words' "it's" >/dev/null 2>&1) || true

cat <<EOF
args: tasks run with args after --.

  /missions/$slug?tab=work
      Work tab: test, reused, with its args (-- -run TestGreet) and Run fresh; say with its args
  /runs
      test with its args, the runs behind it with theirs (open it); say with its args
  /files/demo/$c?view=runs
      the Runs tab: each run with its args, Run again and Run fresh keeping them
  cd $capsule
  $ws run ls                        each task's latest, with its args
  $ws run show test                 its args, and the runs before it, with theirs
  $ws run test -- -run TestGreet    reused: the same args
  $ws run test -- -run TestOther    run: other args
EOF
