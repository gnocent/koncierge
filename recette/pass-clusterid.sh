#!/usr/bin/env bash
# The v18 (B6, criterion 7): another Kafka cluster answers at the address of the one Koncierge follows, on real
# brokers, version by version. The bench is two containers of one broker each (KRaft), A then B, published one after
# the other on 127.0.0.1:18260, with two cluster ids that the test chooses (no compose file: the test writes the
# server.properties and runs the containers itself). The test is TestClusterIDChangeOnARealKafka
# (recette/clusterid_test.go):
#   - Koncierge follows A (actions on, approval of the offsets family, two local accounts): a topic with
#     messages, a group with commits, the answers of the API at a past date noted; a preview of topic.create
#     prepared, a reset of the offsets of the group asked by one operator and left pending;
#   - A is stopped, B starts at the same address (another id, a topic of the same name, the same group with other
#     commits, a topic of its own): the problem cluster_changed under two cycles of topology with the two ids; the
#     execution of the prepared plan, a new preview, a new execution and the approval of the pending request answer
#     409 cluster_changed; the topics, the end offsets and the commits of the group on B, read on B (tools of its
#     container and a client), are unchanged; the answers at the past date are the same; no capture is dated after
#     the first reading of B, no point of the series either;
#   - B is stopped, A starts again: the problem falls, the collection starts again, one collection_gap covers the
#     interval, still no capture nor point of the series in it, the answers at the past date are the same, the
#     request is still pending;
#   - (v18, B8d) B carries a marker in all that is its own (a topic, a group with commits, another retention.ms on the
#     topic of A's name; the broker has no authorizer, so no ACL); the broker of B logs its requests (request logger at
#     TRACE): from the problem on, Koncierge asks it its id and nothing else; the return of A is played twice, and after
#     each: a capture stored after the return, one collection_gap, no other event from B's first answer to two cycles
#     after the return, A's configuration of the topic, and no file of the history (every sqlite file, table and
#     column, the bytes of each file and of its -wal), no answer of the API holds the marker.
# A second test (TestClusterIDDelaysAtTheDefaults) leaves the defaults of the collection (30 s of topology) and
# measures, over three round trips, the delay from B's first answer to the problem and from A's, back, to its fall.
#
#   recette/pass-clusterid.sh [version ...]      default: 3.9.2 4.4.0
#
# Needs docker and Go, and the images apache/kafka:<version> already here (never pulled). About 20 minutes a
# version (the second test alone is about 10). The script holds the lock of the bench (/tmp/kc-banc-clusterid.lock) and one place of two for a bench
# on the machine (/tmp/kc-banc-slot-1.lock or -2, the one that is free, else it waits): do not wrap it in flock.
# The test runs at nice 15; it builds its own copy of the binary of Koncierge (TestMain, outside the repository).
# KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-clusterid: one log per version stays there).
# The lines "fact:" of the test are printed after each pass. Whatever happens, the two containers (kc-cid-a,
# kc-cid-b) are removed at the end. Exit status 0 when the test passed on every version.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-clusterid}
versions=("$@")
# KC_CID_TESTS narrows the run to one of the two tests (a name, or an alternation of names).
tests="^(${KC_CID_TESTS:-TestClusterIDChangeOnARealKafka|TestClusterIDDelaysAtTheDefaults})\$"
if [ ${#versions[@]} -eq 0 ]; then versions=(3.9.2 4.4.0); fi
mkdir -p "$work"

exec 9> /tmp/kc-banc-clusterid.lock
flock 9
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() {
	docker rm -f -v kc-cid-a kc-cid-b > /dev/null 2>&1 || true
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
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 45m -v \
		-run "$tests" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" || true
	echo "findings:"
	grep -E '^ +clusterid_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +clusterid_test.go:[0-9]+: fact: /  - /' || true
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
