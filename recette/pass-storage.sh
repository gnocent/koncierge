#!/usr/bin/env bash
# Criterion 5, a night of about 7 hours with the bench stopped, in WSL. The worst
# case over 15 simulated days ending now: 288 h read every 5 minutes, then 72 h
# at the real pace. Started on a Sunday evening UTC, those 72 h fall in one week
# and fill its file as much as a file can be. Then every screen on the full
# history, the purge of what is due, and 3 large clusters in one instance.
#
# KONCIERGE_PASS_DAYS=36 gives the variant of the steady state (criterion 9): 36
# simulated days (864 h) read every 5 minutes, THEN the same 72 h at the real
# pace, 39 simulated days in all, the test timeout raised to 24 h. The steady
# state is a weekly sawtooth, not a plateau: the week in progress grows by about
# a hundred MiB a day (at a tenth of the scale), then the detail of a closed week
# is purged and its file rewritten to a fraction of its size; week files go
# whole, so between 15 and 22 days of history are kept. The verdicts compare days
# of the spaced phase only, never two regimes. In load.out:
#   - a "daily" line for each simulated day (days 1 to 36 spaced, 37 to 39 real),
#     with the size of each week file;
#   - the "verdict period" line: each of the last 7 spaced days within 5% of its
#     size 7 days before (judged only when those days are past day 22, hence 36
#     spaced days), and a "cycle" line with the minimum and the maximum of those
#     7 days, the maximum being what sizes a disk;
#   - the "verdict week" line: the size of each week file at the first daily
#     reading after its rewrite, the first week of the pass (partial) left out,
#     two full weeks in a row within 10%, and that size over 7, the cost of a day
#     of history (not judged under two full weeks); "ok", "FAILED" or "not judged";
#   - the "steady" line after the 72 h: the directory, each week file and the
#     block bytes by tier, in the same fields as "daily". Read it next to
#     "daily day=36": the difference is what the full fine and coarse tiers add.
# This variant is played at a reduced scale: KONCIERGE_PASS_SCALE (passed on as
# KONCIERGE_LOAD_SCALE, 1 by default) divides the topics, the groups and the rate
# of the preset. The maintenance of an hour grows with the files, and at full size
# the disk of this VM (150 MB/s) writes the whole night for 5 simulated days: the
# shape of the curve, which is what the verdicts judge, does not depend on the
# size (plan v18, C1b and C1d). The bytes written (lines "written") are read on a real disk: a tmpfs counts none.
# The 15 days stay the default (288 h then 72 h, criterion 5), at full size: its
# "daily" lines are only read, and its verdicts say "not judged".
#
# Results in KONCIERGE_PASS_DIR, /tmp/koncierge-pass by default: load.out,
# screens.out, purge.out, three.out. The history stays in data/, to delete by hand.
set -uo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
case "${KONCIERGE_PASS_DAYS:-15}" in
  15) minutes=21600 sparse=288 timeout=14h ;;
  36) minutes=56160 sparse=864 timeout=24h ;;
  *) echo "KONCIERGE_PASS_DAYS is 15 or 36" >&2; exit 1 ;;
esac
pass=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass}
mkdir -p "$pass/data"
if [ -n "$(ls -A "$pass/data")" ]; then
  echo "refused: $pass/data holds a history, delete it first" >&2
  exit 1
fi
begin=$(date +%s)

nice -n 15 make web build
go test -c -o "$pass/load.test" ./internal/collector/
export KONCIERGE_LOAD=1 KONCIERGE_LOAD_DIR="$pass/data" KONCIERGE_LOAD_ID=large KONCIERGE_LOAD_PRESET=pessimistic
export KONCIERGE_LOAD_SCALE=${KONCIERGE_PASS_SCALE:-1}

(cd internal/collector && KONCIERGE_LOAD_MINUTES=$minutes KONCIERGE_LOAD_SPARSE_HOURS=$sparse \
  nice -n 15 "$pass/load.test" -test.run 'TestLoadLarge$' -test.v -test.timeout "$timeout") > "$pass/load.out" 2>&1
echo "exit=$?" >> "$pass/load.out"

# Dates in hours before now: the end of the history, the middle, near its start.
behind=$(( ($(date +%s) - begin) / 3600 + 1 ))
(cd web && KONCIERGE_E2E_DATA="$pass/data" KONCIERGE_E2E_SIM=pessimistic \
  KONCIERGE_SCALE_HOURS="$behind,$((behind + 180)),$((behind + 340))" npx playwright test scale) > "$pass/screens.out" 2>&1
echo "exit=$?" >> "$pass/screens.out"

# On a copy: the full history stays, to look into a slow screen again.
rm -rf "$pass/purged"
cp -r "$pass/data" "$pass/purged"
(cd internal/collector && KONCIERGE_LOAD_DIR="$pass/purged" nice -n 15 "$pass/load.test" -test.run 'TestLoadPurge$' -test.v -test.timeout 2h) > "$pass/purge.out" 2>&1
echo "exit=$?" >> "$pass/purge.out"
rm -rf "$pass/purged"

# 3 large clusters for 30 minutes: the worst reading of each measure.
cat > "$pass/three.yaml" <<EOF
server:
  listen: 127.0.0.1:18095
  data_dir: $pass/three
auth:
  mode: none
clusters:
  - {id: large-1, name: Large 1, sim: large}
  - {id: large-2, name: Large 2, sim: large}
  - {id: large-3, name: Large 3, sim: large}
EOF
bin/koncierge serve -config "$pass/three.yaml" > "$pass/three.log" 2>&1 &
server=$!
: > "$pass/three.metrics"
for _ in $(seq 1 120); do
  sleep 15
  curl -s 127.0.0.1:18095/metrics | grep -E '^koncierge_((topology|offsets|persist)_duration_seconds|heap_bytes|memory_bytes|paced_seconds|panics_total|partial_errors)' >> "$pass/three.metrics"
done
{
  awk '{ if (!($1 in m) || $2 > m[$1]) m[$1] = $2 } END { for (k in m) print k, m[k] }' "$pass/three.metrics" | sort
  grep -E 'VmHWM' "/proc/$server/status"
} > "$pass/three.out"
kill "$server"
wait "$server"
rm -rf "$pass/three"

tail -n 1 "$pass/load.out" "$pass/screens.out" "$pass/purge.out"
