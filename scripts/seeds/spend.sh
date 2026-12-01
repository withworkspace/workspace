#!/usr/bin/env bash
# What Sorrel's agents have spent: a fortnight of the ledger, for the figures on missions, crew, conversations and Settings › Prices.
#
#   scripts/try.sh up marketing spend
#
# It comes after marketing (it's spending on Sorrel's missions). No agent
# runs, so nothing's spent as ws keeps it: the seed puts in the ledger
# (ws.db's spend table) what reading their sessions and runs would have
# kept, by mission, crew, step, model and day, much as a real
# workspace's comes to:
#
# - crew on Claude Code, Opus and Fable, most of it read from the cache;
# - the orchestrator, the judge and the PR writer on Haiku, costed by
#   Claude Code as it does;
# - a crew on cursor-acp, estimated (Cursor's ACP says nothing);
# - a run on codex's gpt-5.5, which ws has no price for;
# - the workspace's own conversations and Team gists.
#
# A crew on a harness ws can't read at all is in the mission itself
# (marketing's crew are on claude), so "not counted" isn't shown here.
set -euo pipefail

dir="$TRY_DIR"
db="$dir/.ws/ws.db"

if [ ! -d "$dir/.ws/missions/dark-mode-for-the-dashboard" ]; then
	echo "spend is spending on marketing's missions: seed it first (scripts/try.sh up marketing spend)" >&2
	exit 1
fi
command -v sqlite3 >/dev/null || { echo "spend needs sqlite3" >&2; exit 1; }

# day <n>: n days ago, UTC.
day() { date -u -v-"$1"d +%Y-%m-%d 2>/dev/null || date -u -d "$1 days ago" +%Y-%m-%d; }

rows=""
# row <source> <model> <days ago> <step> <mission> <kind> <subject> <harness> <input> <output> <cache_write> <cache_read> <cost|NULL> <estimated>
row() {
	rows+="('$1','$2','$(day "$3")',$4,'$5','$6','$7','$8',$9,${10},${11},${12},${13},${14}),"
}

m=dark-mode-for-the-dashboard
row "session claude/dm-c1" claude-opus-5-5 3 1 $m crew c1 claude 2100 61000 410000 18200000 NULL 0
row "session claude/dm-c1" claude-opus-5-5 2 1 $m crew c1 claude 900 38000 150000 9400000 NULL 0
row "session claude/dm-c1" claude-opus-5-5 2 2 $m crew c1 claude 400 22000 90000 6100000 NULL 0
row "run dm-o1" claude-haiku-5-5 3 0 $m orchestrate run-1 claude 40 3100 52000 210000 0.031 0
row "run dm-o2" claude-haiku-5-5 2 0 $m orchestrate run-2 claude 30 2800 48000 260000 0.029 0
row "run dm-j1" claude-haiku-5-5 2 1 $m check "step 1" claude 20 1900 61000 90000 0.019 0

m=reminders-for-overdue-invoices
row "record $m/c1" "claude-opus-5-5[context=300k,effort=medium,fast=false]" 4 1 $m crew c1 cursor-acp 61000 54000 0 9300000 NULL 1
row "session claude/rm-c2" claude-fable-5-2 1 2 $m crew c2 claude 1200 44000 380000 12100000 NULL 0
row "run rm-o1" claude-haiku-5-5 4 0 $m orchestrate run-1 claude 50 2600 51000 180000 0.027 0
row "run rm-x1" gpt-5.5 1 2 $m check "step 2" codex 18000 2100 0 41000 NULL 0

m=invoice-totals-off-by-a-penny
row "session claude/ip-c1" claude-opus-5-5 9 1 $m crew c1 claude 3000 92000 620000 31000000 NULL 0
row "session claude/ip-c2" claude-sonnet-5-5 8 2 $m crew c2 claude 600 18000 120000 2400000 NULL 0
row "run ip-pr" claude-haiku-5-5 8 0 $m pr demo/penny claude 12 1400 22000 30000 0.009 0

m=export-invoices-as-csv
row "session claude/ex-c1" claude-fable-5-2 12 1 $m crew c1 claude 1500 71000 520000 22500000 NULL 0
row "session claude/ex-c2" claude-opus-5-5 11 2 $m crew c2 claude 700 26000 140000 7300000 NULL 0
row "session claude/ex-c3" claude-opus-5-5 10 3 $m crew c3 claude 300 9000 60000 2100000 NULL 0

row "run talk-1" claude-sonnet-5-5 5 0 "" conversation w1 claude 300 6100 140000 820000 0.71 0
row "run talk-2" claude-sonnet-5-5 1 0 "" conversation w2 claude 200 3400 90000 410000 0.42 0
for d in 13 11 9 7 5 3 1; do
	row "run team-$d" claude-haiku-5-5 "$d" 0 "" team "gist main" claude 20 1600 36000 51000 0.011 0
done

sqlite3 "$db" <<SQL
.timeout 5000
BEGIN;
INSERT OR REPLACE INTO spend (source, model, day, step, mission, kind, subject, harness, input, output, cache_write, cache_read, cost, estimated)
VALUES ${rows%,};
UPDATE meta SET value = value + 1 WHERE key = 'seq';
INSERT OR REPLACE INTO changes (topic, seq) SELECT 'spend', value FROM meta WHERE key = 'seq';
COMMIT;
SQL
echo "spend: $(sqlite3 "$db" 'SELECT count(*) FROM spend') lines in the ledger"
