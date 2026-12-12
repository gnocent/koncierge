#!/usr/bin/env bash
# Item B9 of the v17 (piste B), on real Kafka 3.9.2 and 4.4.0: what Koncierge says of a Kafka 4.x cluster. The
# tests are in recette/kafka4_test.go:
#   TestKafka4ClusterOnARealKafka, on the bench banc-consoles/elr (one dedicated KRaft controller and three
#   brokers, two Docker networks), in three subtests of one bench:
#     - features: the field features of the summary of the cluster (GET /api/v1/clusters/{id}/summary) and the
#       line features of koncierge check are what kafka-features.sh describe says (3.9.2: metadata.version
#       alone; 4.4.0: the finalized features, the level of metadata.version mapped by kafka-features.sh
#       version-mapping);
#     - elr: a topic of three replicas (min.insync.replicas=2, 50 messages with acks=all), the three replicas
#       stopped one after the other (the leader last), then the return of the first (out of the ELR), then of
#       one of the ELR. At each stage the partitions of the API (leader, ISR, replicas, elr, last_known_elr)
#       and the broker_lost problems of the home (elr.resumable, elr.brokers, elr.emptied) are what
#       kafka-topics.sh --describe says; the return of a broker out of the ELR changes nothing; the return of
#       one of the ELR reopens the partition without losing a message, and Koncierge is never restarted. On
#       3.9.2: the same stops, and on the whole test (a watcher, once a second) no elr field anywhere and no
#       collection error about the request;
#     - isolated: a broker cut from the network of the controller (docker network disconnect) and still
#       reached by its listener of the clients is broker_lost for the 30 s of confirmation (counted from the
#       first reading that does not list it), then broker_fenced (warn, its partitions counted there and not
#       twice, fenced on the map) and never broker_lost again, and the problem falls when it is reconnected;
#       a stopped broker (docker stop -t 30, which answers ApiVersions for a few seconds) is broker_lost and
#       never broker_fenced; three restarts (a watcher reads the problems every 50 ms) never show
#       broker_fenced.
#   TestKafka4DedicatedControllerOnARealKafka, on banc-consoles/meta/compose.dedicated3.yaml (three dedicated
#   controllers): one controller stopped is controller_lost (warn, 2 voters of 3 answer); two stopped keep
#   the problem (it is read at every reading) and make it severe with the quorum unread (the quorum no longer
#   answers: no count of voters that answer) within 150 s; both back, the problem falls; and, from the first
#   stop to the return, neither broker_lost nor broker_mute is ever read.
#
#   recette/pass-kafka4.sh [image-tag ...]      default: 3.9.2 4.4.0 (a tag, or a full image name)
#
# The pass takes /tmp/kc-banc-kafka4.lock, /tmp/kc-banc-meta.lock (the bench of the dedicated controllers is
# the one of recette/pass-meta.sh dedicated3: same ports and project) and one of the two places
# /tmp/kc-banc-slot-1.lock and -2.lock (the one that is free, else it waits): do not wrap it in flock.
#
# Needs docker and Go, and the images already here (never pulled), apache/kafka:4.4.0 included (the
# version-mapping of its tool names the level of metadata.version). Each image is a pass of about 20 minutes,
# one after the other; the benches are four then six JVMs of 256 MB at most, and the tests run at nice 15 (the
# workstation is limited by its CPU). The tests build their own copy of the binary of Koncierge in a temporary
# directory (TestMain). KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-kafka4: one log per
# image stays there). The lines "fact:" of the tests (the delays, what Koncierge shows when it cannot read) are
# printed after each pass. Whatever happens, the benches are removed at the end. Exit status 0 when every test
# passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-kafka4}
images=()
for a in "$@"; do
	case "$a" in
	*/*) images+=("$a") ;;
	*) images+=("apache/kafka:$a") ;;
	esac
done
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
mkdir -p "$work"

exec 9> /tmp/kc-banc-kafka4.lock
flock 9
exec 6> /tmp/kc-banc-meta.lock
flock 6
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() {
	docker compose -f banc-consoles/elr/compose.yaml down -v --remove-orphans > /dev/null 2>&1 || true
	docker compose -f banc-consoles/meta/compose.dedicated3.yaml down -v --remove-orphans > /dev/null 2>&1 || true
}
trap bench_down EXIT

rows=()
fails=0
for image in "${images[@]}"; do
	missing=""
	for need in "$image" apache/kafka:4.4.0; do
		if ! docker image inspect "$need" > /dev/null 2>&1; then missing=$need; fi
	done
	if [ -n "$missing" ]; then
		echo "$missing is not here, and images are never pulled"
		rows+=("$image|MISSING")
		fails=$((fails + 1))
		continue
	fi
	log="$work/$(tr '/:' '--' <<< "$image").log"
	echo
	echo "=== $image ==="
	bench_down
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 60m -v \
		-run '^TestKafka4(Cluster|DedicatedController)OnARealKafka$' ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E '^ +kafka4_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +kafka4_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 40 || true
		rows+=("$image|FAIL ($((SECONDS - start)) s)")
		fails=$((fails + 1))
	else
		rows+=("$image|PASS ($((SECONDS - start)) s)")
	fi
done

echo
echo "=== result ==="
for row in "${rows[@]}"; do printf '%-24s %s\n' "${row%%|*}" "${row#*|}"; done
exit $((fails > 0 ? 1 : 0))
