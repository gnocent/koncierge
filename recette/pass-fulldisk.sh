#!/usr/bin/env bash
# The v18 (C5): the full disk, tried. An experiment: the passes judge what Koncierge does, one verdict per point of
# criterion 11 of the frame, and the failures are the entry of the step I2 (nothing is corrected here). The
# tests are TestFullDisk, TestFullDiskLong and TestFullDiskCompaction (recette/fulldisk_test.go):
#   - Koncierge runs in a container of alpine:3.21 (the binary, built statically out of the repository, is mounted
#     read-only with its configuration), on a simulated cluster (sim: small, no Kafka, cycles of 3 s). Its data_dir is
#     a volume tmpfs of 48 MiB (a named volume of the local driver, mounted nocopy), shared with a second container
#     (the filler) that fills it with dd, keeps it full, and gives the room back;
#   - TestFullDisk: 1. the process stays alive during at least ten cycles with the disk full; 2. storage_failed is
#     served within two cycles (2b: and says since when); 3. summary, topics, groups and map keep answering 200
#     with data that moves; 4. a login, a write of the preferences and an audited action (token.create) with the
#     disk full: the answers, and the audit trail afterwards; 5. the room given back: the collection resumes
#     within one cycle, storage_failed falls, a collection_gap covers the stretch (its bounds against the times of
#     the filling and of the release); 6. PRAGMA integrity_check of every file after the clean stop (files copied
#     out of the volume); 8. koncierge backup towards a volume smaller than the base: refused, exit code not 0,
#     no .partial left (a control towards a big volume must succeed);
#   - TestFullDiskLong (about 12 minutes): the disk stays full across the first flush of the series (5 min after the
#     start) and across the next one, after the release: L1 alive, L2 storage_failed up for the whole stay, L3
#     storage_failed down within one cycle of the release, L4 the points that only the memory held when the first
#     flush failed are in the stored series afterwards;
#   - TestFullDiskIdle (about 2 minutes, I2e): the idle time of the connections is shortened to 5 s
#     (KONCIERGE_TEST_CONN_IDLE), the disk is filled, nothing asks anything for 45 s, then the live screens are asked
#     with the session of before: I1 the session is still read (503 auth_unavailable before I2e);
#   - TestFullDiskCompaction (about 12 minutes: the first pruning of a start comes after 5 minutes): 7. a closed week
#     whose detail is due, a disk with 1 MiB of room, the VACUUM of the week (7a: the process and the base hold,
#     7c: Koncierge starts on 64 KiB of room), then the room back and a new start (7b: the compaction is done).
#   Each verdict is a line "verdict N: OK|FAIL - ..."; the facts found out are lines "fact: ...".
#
#   recette/pass-fulldisk.sh [TestFullDisk|TestFullDiskLong|TestFullDiskIdle|TestFullDiskCompaction ...]      default: the four
#
# Needs docker and Go, and the image alpine:3.21 already here (never pulled). The script holds the lock of the
# pass (/tmp/kc-banc-fulldisk.lock) and one place of two for a bench on the machine (/tmp/kc-banc-slot-1.lock or
# -2, the one that is free, else it waits): do not wrap it in flock. The tests run at nice 15 and build their own
# static copy of the binary of Koncierge. KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-fulldisk:
# one log per test stays there). Whatever happens, the containers kcfd-* and the volumes kcfd-* are removed at the
# end. Exit status 0 when every verdict is OK.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-fulldisk}
tests=("$@")
if [ ${#tests[@]} -eq 0 ]; then tests=(TestFullDisk TestFullDiskLong TestFullDiskIdle TestFullDiskCompaction); fi
mkdir -p "$work"

exec 9> /tmp/kc-banc-fulldisk.lock
flock 9
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() {
	docker rm -f kcfd-koncierge kcfd-filler > /dev/null 2>&1 || true
	docker volume rm -f kcfd-data kcfd-bk-small kcfd-bk-big > /dev/null 2>&1 || true
}
trap bench_down EXIT

if ! docker image inspect alpine:3.21 > /dev/null 2>&1; then
	echo "alpine:3.21 is not here, and images are never pulled"
	exit 1
fi

rows=()
fails=0
for name in "${tests[@]}"; do
	log="$work/$name.log"
	echo
	echo "=== $name ==="
	bench_down
	start=$SECONDS
	status=0
	nice -n 15 go test -tags bench -count=1 -timeout 40m -v -run "^${name}\$" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" || true
	echo "findings:"
	grep -E '^ +fulldisk_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +fulldisk_test.go:[0-9]+: fact: /  - /' || true
	echo "verdicts:"
	grep -E '^ +fulldisk_test.go:[0-9]+: verdict ' "$log" | sed -E 's/^ +fulldisk_test.go:[0-9]+: /  /' || true
	if [ $status -ne 0 ]; then
		echo "the whole log is $log"
		if ! grep -qE 'verdict .*: FAIL' "$log"; then
			echo "the test failed with no verdict FAIL (an error of the bench itself):"
			grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -vE 'fact: |verdict ' | head -n 40 || true
		fi
		rows+=("$name|FAIL ($((SECONDS - start)) s)")
		fails=$((fails + 1))
	else
		rows+=("$name|PASS ($((SECONDS - start)) s)")
	fi
done

echo
echo "=== result ==="
for row in "${rows[@]}"; do printf '%-24s %s\n' "${row%%|*}" "${row#*|}"; done
exit $((fails > 0 ? 1 : 0))
