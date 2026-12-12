#!/usr/bin/env bash
# The v17 (A8): the share groups on a real broker, version by version. The bench is banc-consoles/groups4
# (one broker in KRaft; the state topic of the share groups at one replica). The test is
# TestShareGroupsAgainstTheBroker (recette/share_test.go):
#   - 4.4.0 (the share groups are on): five share groups (up to date, slow, stopped, with a message not
#     acknowledged below an acknowledged range, with no member since before Koncierge started) read by share
#     consumers of franz-go, and a classic group. The lag of each group and of each partition that Koncierge
#     says is the Lag that the broker counts (DescribeShareGroupOffsets read every 400 ms, and
#     kafka-share-groups.sh --describe once the groups no longer move): between the readings of the oracle in
#     motion, equal when frozen; start offset and end too; verdict stopped and problem stopped_with_lag for the
#     groups with no member and a lag, no no_reader on their topics; the types and counts of the list; the
#     six actions on offsets refused from the preview (409 share_group), the state of the groups by the
#     tool of Kafka identical before and after;
#   - 3.9.2 (no share group): counts.type.share at 0, the classic groups as Kafka says them, no reading in
#     error, nothing about the share groups in the logs of Koncierge nor of the broker.
#   The case of an account without the right Describe on the group has no ACL on this bench: the unit tests
#   cover it.
#
#   recette/pass-share.sh [version ...]      default: 3.9.2 4.4.0
#
# Needs docker and Go, and the images apache/kafka:<version> already here (never pulled). About 4 minutes on
# 4.4.0, 2 on 3.9.2. The script holds the lock of the bench (/tmp/kc-banc-groups4.lock, shared with
# pass-groups4.sh) and one place of two for a bench on the machine (/tmp/kc-banc-slot-1.lock or -2, the one
# that is free, else it waits): do not wrap it in flock. The test runs at nice 15; it builds its own copy of the
# binary of Koncierge (TestMain). KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-share: one log
# per version stays there). The lines "fact:" of the test are printed after each pass. Whatever happens, the bench
# is removed at the end. Exit status 0 when the test passed on every version.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-share}
versions=("$@")
if [ ${#versions[@]} -eq 0 ]; then versions=(3.9.2 4.4.0); fi
mkdir -p "$work"

exec 9> /tmp/kc-banc-groups4.lock
flock 9
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() {
	docker compose -f banc-consoles/groups4/compose.yaml down -v --remove-orphans > /dev/null 2>&1 || true
}
trap bench_down EXIT

rows=()
fails=0
for v in "${versions[@]}"; do
	image="apache/kafka:$v"
	if ! docker image inspect "$image" > /dev/null 2>&1; then
		echo "$image is not here, and images are never pulled"
		rows+=("$v|MISSING")
		fails=$((fails + 1))
		continue
	fi
	log="$work/$v.log"
	echo
	echo "=== Kafka $v ==="
	bench_down
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 15m -v \
		-run '^TestShareGroupsAgainstTheBroker$' ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" || true
	echo "findings:"
	grep -E '^ +share_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +share_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 40 || true
		rows+=("$v|FAIL ($((SECONDS - start)) s)")
		fails=$((fails + 1))
	else
		rows+=("$v|PASS ($((SECONDS - start)) s)")
	fi
done

echo
echo "=== result ==="
for row in "${rows[@]}"; do printf '%-10s %s\n' "${row%%|*}" "${row#*|}"; done
exit $((fails > 0 ? 1 : 0))
