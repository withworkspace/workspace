#!/usr/bin/env bash
# Pull requests of yours for a branch with a merge queue: one ready to add to it, one waiting on its checks, and one in it.
#
# For looking at merging where a base branch has a merge queue, from the
# Reviews page, a pull request's review and Find:
#
#   scripts/try.sh up merge-queue
#
# demo's main is given a merge queue for these (isMergeQueueEnabled, on
# each). #27 is yours, approved and green: merging it adds it to the queue
# (Add to merge queue). #28 is yours, approved with its checks running:
# Merge when ready, though demo has auto-merge off here, as GitHub lets a
# branch with a queue. #29 is yours and in the queue, second, behind
# alice's #30: it says so, and can be taken out (Leave). The stand-in
# GitHub has nothing running its queue: what's in it stays there till
# it's taken out. To see one the queue put out, take isInMergeQueue and
# mergeQueueEntry off #29 in .remotes/github.json and wait for the list to
# be read again: you're told. It asks no agent anything.
set -euo pipefail

dir="$TRY_DIR"
src="$dir/.remotes/demo"

# pr <number> <branch> <subject> <file=text>: a pull request's commit on
# demo's remote, off main, its ref where GitHub keeps it.
pr() {
	local number="$1" branch="$2" subject="$3" pair="$4"
	git -C "$src" checkout -q -B "$branch" main
	printf '%b' "${pair#*=}" >"$src/${pair%%=*}"
	git -C "$src" add -A
	git -c user.name="ws test" -c user.email=you@example.com -c commit.gpgsign=false -C "$src" commit -q -m "$subject"
	git -C "$src" update-ref "refs/pull/$number/head" HEAD
}

pr 27 you/retry "Retry a greeting that fails" 'retry.go=package main\n\nconst retries = 3\n'
pr 28 you/timeout "Give up on a greeting after a while" 'timeout.go=package main\n\nconst timeoutSeconds = 5\n'
pr 29 you/colour "Greet in colour on a terminal" 'colour.go=package main\n\nconst green = "\\033[32m"\n'
pr 30 alice/locale "Greet in the user's language" 'locale.go=package main\n\nvar locale = "en"\n'
git -C "$src" checkout -q main

node -e '
	const fs = require("fs"), file = process.argv[1], sha = JSON.parse(process.argv[2]);
	const all = JSON.parse(fs.readFileSync(file, "utf8"));
	const demo = all.repos.demo;
	const url = demo.prs[0].url.replace(/\d+$/, "");
	const now = new Date().toISOString();
	const pr = (number, title, author, branch, more) => ({number, title, authorLogin: author, headRefName: branch, baseRefName: "main",
		headRefOid: sha[branch], url: url + number, reviewDecision: "APPROVED", statusRollup: "success", mergeable: "MERGEABLE", mergeStateStatus: "CLEAN",
		isMergeQueueEnabled: true, additions: 3, deletions: 0, changedFiles: 1, createdAt: now, updatedAt: now,
		latest: [{author: author === "you" ? "alice" : "you", state: "APPROVED", submittedAt: now, commit: sha[branch]}], ...more});
	// As GitHub has one in a queue read: open, and nothing known of whether it merges.
	const queued = (position) => ({isInMergeQueue: true, mergeable: "UNKNOWN", mergeStateStatus: "UNKNOWN",
		mergeQueueEntry: {position, state: "AWAITING_CHECKS", enqueuedAt: now, estimatedTimeToMerge: 600 * position}});
	demo.prs.push(
		pr(27, "Retry a greeting that fails", "you", "you/retry", {}),
		pr(28, "Give up on a greeting after a while", "you", "you/timeout", {statusRollup: "pending"}),
		pr(29, "Greet in colour on a terminal", "you", "you/colour", queued(2)),
		pr(30, "Greet in the user\u0027s language", "alice", "alice/locale", queued(1)),
	);
	demo.merge = {...(demo.merge || {methods: ["squash", "merge", "rebase"]}), autoMerge: false};
	fs.writeFileSync(file, JSON.stringify(all, null, 2));
' "$dir/.remotes/github.json" "$(printf '{"you/retry":"%s","you/timeout":"%s","you/colour":"%s","alice/locale":"%s"}' \
	"$(git -C "$src" rev-parse you/retry)" "$(git -C "$src" rev-parse you/timeout)" "$(git -C "$src" rev-parse you/colour)" "$(git -C "$src" rev-parse alice/locale)")"

echo "Reviews: demo#27 ready for main's merge queue (Add to merge queue), demo#28 waiting on its checks (Merge when ready), demo#29 in the queue, 2nd (Leave), behind alice's demo#30."
