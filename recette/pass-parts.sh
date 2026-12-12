#!/usr/bin/env bash
# Criterion 6 of the v10 on a real Kafka, in WSL: partitions of two topics are reassigned in one
# job, and a partial undo puts back the partitions picked and no other (TestRealPartsAndPartialUndo).
# The bench is banc-consoles/offsets (four brokers in KRaft); Kafka itself, asked by franz-go, is the
# oracle for the replicas before, after the move, after a move by hand and after the undo, and
# Koncierge says that partition moved by hand (after.since, undo_moved_since).
#
#   recette/pass-parts.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#   recette/pass-parts.sh throttle [image ...]
#       the v21 (T7.2), a pass of its own (about 40 minutes an image): a topic of 2,000 partitions of 3 replicas, 1,600 of
#       them moved by a job started through the API (5 moves at once at most, a step every 5 s); TestThrottleOfATopicOf2000PartitionsOnARealKafka
#       (recette/throttle_big_test.go) reads leader.replication.throttled.replicas and
#       follower.replication.throttled.replicas in a tight loop of DescribeConfigs (and by kafka-configs.sh --describe) while the job works (none is
#       over 30,000 bytes, the job is made of several lots), then checks that the job is done and the throttle lifted.
#
# Needs docker and Go, and the images already here (never pulled). Each image is a pass of a few
# minutes, one after the other. The brokers are capped (docker update --cpus, KC_BROKER_CPU_CAP,
# 0.5 by default: nice does not reach Docker) and the test runs at nice 10, the workstation being
# limited by its CPU. The bench is the one of the other passes of the bench offsets: the script waits for
# /tmp/kc-banc-offsets.lock, then for one of the two places of the machine (/tmp/kc-banc-slot-1.lock, -2); do not
# wrap it in flock. Whatever happens, the bench is removed at the end. KONCIERGE_PASS_DIR is the working
# directory (/tmp/koncierge-pass-parts: one log per image stays there). The lines "fact:" of the
# test are printed after each pass. Exit status 0 when the test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-parts}
mode=classic
if [ "${1:-}" = throttle ]; then mode=throttle; shift; fi
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
test_name='^TestRealPartsAndPartialUndo$'
timeout=20m
if [ "$mode" = throttle ]; then
	test_name='^TestThrottleOfATopicOf2000PartitionsOnARealKafka$'; timeout=120m
	# 1,500 replicas a broker do not fit in the heap of the bench, which the first brokers left out of memory.
	export KC_OFFSETS_HEAP="-Xms512m -Xmx1024m" KC_OFFSETS_MEM=1536m
fi
mkdir -p "$work"
# The bench, then a place among the two (the other passes of the bench offsets wait here, so that the cleanup below
# removes nobody else's containers).
exec 9> /tmp/kc-banc-offsets.lock
flock 9
slot=
while [ -z "$slot" ]; do
	for n in 1 2; do
		exec 8> "/tmp/kc-banc-slot-$n.lock"
		if flock -n 8; then slot=$n; break; fi
	done
	[ -n "$slot" ] || sleep 10
done
echo "bench offsets and place $slot taken"

bench_down() {
	docker ps -aq --filter name=^kc-offsets-c | xargs -r docker rm -f > /dev/null 2>&1 || true
	docker compose -f banc-consoles/offsets/compose.yaml down -v > /dev/null 2>&1 || true
}
trap bench_down EXIT

rows=()
fails=0
for image in "${images[@]}"; do
	if ! docker image inspect "$image" > /dev/null 2>&1; then
		echo "$image is not here, and images are never pulled"
		rows+=("$image|MISSING")
		fails=$((fails + 1))
		continue
	fi
	log="$work/$(tr '/:' '--' <<< "$image")$([ "$mode" != throttle ] || echo -throttle).log"
	echo
	echo "=== $image ==="
	bench_down
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image nice -n 10 go test -tags bench -count=1 -timeout "$timeout" -v \
		-run "$test_name" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E '^ +[a-z_0-9]+_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +[a-z_0-9]+_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 30 || true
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
