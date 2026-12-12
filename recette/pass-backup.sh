#!/usr/bin/env bash
# The v18 (C4), criterion 10: the backup of a large base, tried. It runs on the base of the load pass
# (recette/pass-storage.sh), once that pass is over: KONCIERGE_PASS_DIR (/tmp/koncierge-pass by default) holds
# data/, and the script writes the copy and its results beside it. The test is TestBackupLarge
# (recette/backup_test.go):
#   1. a server starts on data/ with the cluster "large" and the preset "pessimistic" of the load pass (the same
#      identifier and the same preset, or the check of the identifier of the cluster would raise cluster_changed),
#      and collects; the routes that read the history are read at three past dates (the reference);
#   2. while it runs, "koncierge backup" copies data/ into backup/ (refused if backup/ exists and holds something);
#   3. the first server is stopped, a second starts on backup/, and the routes are read again at the same dates.
# Results in KONCIERGE_PASS_DIR/backup.out:
#   - "measure" lines: the time of the copy, the size of the source and of the copy, the swelling of the -wal files
#     (the largest total seen by a poll every 100 ms during the copy, against the total before), the cycles of the
#     collector seen during the copy;
#   - "verdict" lines, "ok", "FAILED" or "not judged" (a check that could not be made, which fails the pass):
#     copy, collecting, no_gap, restart, date_start, date_middle, date_late (what each says is in the header of
#     recette/backup_test.go);
#   - the commands' own output: backup-copy.log (the lines of koncierge backup), backup-1.log and backup-2.log (the
#     two servers), backup.test.log (the test).
# Exit status 0 when every verdict is ok. The servers are stopped whatever happens. The first server writes into
# data/ (its readings, a collection_gap for the time since the end of the load), and the second into backup/: the
# folders are no longer what they were. Delete backup/ by hand before another run.
#
#   KONCIERGE_PASS_DIR=/tmp/koncierge-pass recette/pass-backup.sh
#
# KONCIERGE_BACKUP_WAIT (20m) is how long a server may take to give its first summary on a base of several Gio;
# KONCIERGE_BACKUP_PRESET names the preset of the simulator when the load pass was not played with pessimistic
# (pessimistic10 for a pass at a tenth of the size, KONCIERGE_PASS_SCALE=10 of pass-storage.sh).
# KONCIERGE_BACKUP_TIMEOUT (6h) is the timeout of the test. KONCIERGE_BACKUP_TAMPER=1 empties the series of the copy
# before the second start: the proof that the verdicts of the dates can fail (on a copy of work, never on the base of
# a pass).
set -uo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
pass=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass}
if [ ! -d "$pass/data" ] || [ -z "$(ls -A "$pass/data")" ]; then
  echo "refused: $pass/data holds no history, run the load pass first" >&2
  exit 1
fi
if [ -e "$pass/backup" ] && { [ ! -d "$pass/backup" ] || [ -n "$(ls -A "$pass/backup")" ]; }; then
  echo "refused: $pass/backup exists and is not empty, delete it first" >&2
  exit 1
fi
out="$pass/backup.out"
log="$pass/backup.test.log"
rm -f "$pass/backup.pid" "$pass/backup-copy.log" "$pass/backup-1.log" "$pass/backup-2.log"

# The test stops its servers itself; this is for a test that dies before (a timeout, a kill).
stop_servers() {
  if [ -s "$pass/backup.pid" ]; then
    pid=$(cat "$pass/backup.pid")
    kill "$pid" 2> /dev/null && sleep 2 && kill -9 "$pid" 2> /dev/null
    rm -f "$pass/backup.pid"
  fi
}
trap stop_servers EXIT
trap 'exit 130' INT TERM

status=0
KONCIERGE_BACKUP=1 KONCIERGE_PASS_DIR="$pass" nice -n 15 \
  go test -tags bench -count=1 -timeout "${KONCIERGE_BACKUP_TIMEOUT:-6h}" -v -run '^TestBackupLarge$' ./recette/ > "$log" 2>&1 || status=$?
stop_servers

# A test that ended without a verdict line of its own (a build that fails, a timeout) is a failure, not a pass.
if [ ! -s "$out" ] || { [ $status -ne 0 ] && ! grep -qE '^verdict [a-z_]+: (FAILED|not judged)' "$out"; }; then
  echo "verdict pass: FAILED - the test ended with status $status and no verdict of its own, see $log" >> "$out"
fi
grep -E '^(measure|fact|verdict)' "$out"
bad=$(grep -cE '^verdict [a-z_]+: (FAILED|not judged)' "$out")
ok=$(grep -cE '^verdict [a-z_]+: ok' "$out")
echo "verdicts: $ok ok, $bad not ok (test status $status); the whole log is $log"
[ "$bad" -eq 0 ] && [ "$ok" -ge 7 ] && [ "$status" -eq 0 ]
