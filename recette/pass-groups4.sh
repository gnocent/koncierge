#!/usr/bin/env bash
# Item 5 of the v15, on a real Kafka 4.4: the share groups and the streams groups (Kafka 4.2 and later)
# raise no false problem and show their members. The bench is banc-consoles/groups4 (one broker in
# KRaft, with the state topic of the share groups at one replica). The test is TestShareAndStreamsGroupsOn4
# (recette/groups4_test.go):
#   - a share consumer (kafka-console-share-consumer.sh --group s-grp) on a topic of three partitions that is
#     fed all the time, and WordCountDemo with group.protocol=streams (the group of KIP-1071, a file of
#     properties) on a topic that is fed all the time too, on the JVM of the registry image (glibc: RocksDB
#     does not load in the Alpine image of Kafka) and the libraries of the broker;
#   - Kafka says the type of each group (ListGroups: share, streams) and its members (kafka-share-groups.sh,
#     kafka-streams-groups.sh --members); Koncierge says the same type and the same number of members, and
#     the topic each group reads;
#   - for 75 s (long enough for Streams to commit and show a lag): no problem stopped_with_lag, and none
#     no_reader on a topic that a group reads; the lag of the streams group was seen above 0, so that
#     the absence of stopped_with_lag proves something;
#   - the gestures on a group (lot B2b of the v30, recette/groups4_gestes_test.go): every one is refused 409 share_group for the share
#     group, the new ones 409 streams_group for the streams group (TestShareAndStreamsGroupsOn4, at its end); and TestGesteStaticLeftOn4,
#     a group of the consumer protocol whose only member is a static one that has stopped: Koncierge blocks a reset exactly while Kafka
#     does not call the group empty, and removing that member ends in an empty group with its positions kept.
#
#   recette/pass-groups4.sh [image ...]      default: apache/kafka:4.4.0
#
# Needs docker and Go, and the images already here (never pulled): the Kafka image (4.2 or later) and
# confluentinc/cp-schema-registry:7.9.1. About 4 minutes per image. The script holds the lock of the bench
# (/tmp/kc-banc-groups4.lock) and one place of two for a bench on the machine (/tmp/kc-banc-slot-1.lock or -2,
# the one that is free, else it waits): do not wrap it in flock. The test runs at nice 15; it builds its own copy of
# the binary of Koncierge (TestMain). KONCIERGE_PASS_DIR is the working directory
# (/tmp/koncierge-pass-groups4: one log per image stays there). The lines "fact:" of the test are printed after each
# pass. Whatever happens, the bench is removed at the end. Exit status 0 when the test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-groups4}
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:4.4.0); fi
registry=${KC_REGISTRY_IMAGE:-confluentinc/cp-schema-registry:7.9.1}
mkdir -p "$work"

exec 9> /tmp/kc-banc-groups4.lock
flock 9
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() {
	docker rm -f kc-g4rec-streams > /dev/null 2>&1 || true
	docker compose -f banc-consoles/groups4/compose.yaml down -v --remove-orphans > /dev/null 2>&1 || true
}
trap bench_down EXIT

rows=()
fails=0
for image in "${images[@]}"; do
	missing=""
	for need in "$image" "$registry"; do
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
	KC_KAFKA_IMAGE=$image KC_REGISTRY_IMAGE=$registry nice -n 15 go test -tags bench -count=1 -timeout 25m -v \
		-run '^(TestShareAndStreamsGroupsOn4|TestGesteStaticLeftOn4)$' ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^(--- |ok|FAIL|PASS)' "$log" || true
	echo "findings:"
	grep -E '^ +groups4_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +groups4_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 30 || true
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
