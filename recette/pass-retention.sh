#!/usr/bin/env bash
# Criterion 10 of the v16 (the corridor of retention of a group, item 11 of the frame), on a real Kafka, on the
# bench banc-consoles/offsets with the check of the retention every 5 s (compose.topics.yaml, up-topics.sh; the
# existing compose is not touched). The test is TestRetentionOnARealKafka (recette/retention_test.go): a topic of
# two partitions with retention.ms of 3 hours and segment.ms of 5 s (segments of 10 s of the stream, as Kafka
# closes them: 40 messages), written to at 4 messages a second a partition, read by a coordinated group of two members at 1 message a second a partition (it reads, commits and
# falls behind); one Koncierge reads the cluster every 2 s. Kafka itself is the oracle (ListOffsets earliest and
# OffsetFetch every second): the real instant of the catch is the first sample in which the start of the log is past
# the position of the group, 6 minutes after the run begins on partition 0 and 12 minutes on partition 1. The test
# compares with it:
#   - before: the zone (danger) and the hour of the catch announced by the route of the corridor, at ± a segment
#     (a step of the start is 13 s of the hour, the position gaining by 3 messages a second where the start climbs
#     by 4) and a reading of the real instant;
#   - after: the zone overrun, the date of the catch and the messages lost against the oracle (start - position,
#     at the reading of the minute);
#   - the problem retention_risk raised, its item with the partitions overrun and the nearest deadline.
# The route does not project with less than 2 hours of data: before Koncierge starts, the test writes into its
# store 2 h 15 min of the same steady regime (the coarse series of the start, the end and the position, ending at
# the last full hour, on the offsets that Kafka holds after the topic has been filled with the stream of 3 hours
# written with its own timestamps). Nothing in the product is changed or switched on. See the head of the test.
#
#   recette/pass-retention.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker and Go, and the images already here (never pulled). Each image is a pass of about 25 minutes, one
# after the other; the bench is four JVMs of 256 MB at most, and the tests run at nice 15. The bench is shared with
# the other passes of the bench offsets: the script waits for /tmp/kc-banc-offsets.lock, then for one of the two
# places of the machine (/tmp/kc-banc-slot-1.lock, -2). Environment: KONCIERGE_PASS_DIR is the working directory
# (/tmp/koncierge-pass-retention: one log per image stays there). The lines "fact:" of the test are printed after
# each pass. Whatever happens, the bench is removed at the end. Exit status 0 when the test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-retention}
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
# Bare versions are the images of Kafka here: 3.9.2 is apache/kafka:3.9.2.
for i in "${!images[@]}"; do
	case "${images[$i]}" in */*) ;; *) images[$i]="apache/kafka:${images[$i]}" ;; esac
done
mkdir -p "$work"

# The bench, then a place among the two; the other passes of the bench offsets wait here, so that
# the cleanup below removes nobody else's containers.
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
	log="$work/$(tr '/:' '--' <<< "$image").log"
	echo
	echo "=== $image ==="
	bench_down
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 60m -v \
		-run '^TestRetentionOnARealKafka$' ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E '^ +[a-z_0-9]+_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +[a-z_0-9]+_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z_0-9]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 30 || true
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
