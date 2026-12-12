#!/usr/bin/env bash
# Criterion 6.4 of the v15, on a real Kafka: a consumer that assigns its partitions itself (assign(),
# as Flink and Spark do) commits into a group without joining it, so Kafka sees an Empty group with no
# protocol type and no member, whatever the consumer does. Koncierge judges it by its commits, on the
# bench banc-consoles/offsets (one Koncierge, two clusters of the bench: main with the stream of
# __consumer_offsets, caps with consumer_offsets: false):
#   - a consumer that commits every 5 s and reads a little slower than the topic is written to is
#     "manual" and "active" (by the stream on main, by the captures on caps), is not told stopped with
#     lag, reads at a speed, and the preview of a reset on it warns group_reads_still (not run);
#   - a consumer that joins its group (subscribe), once stopped, keeps protocol_type=consumer, is not
#     manual, and is told stopped with lag as in the v14;
#   - the consumers stopped: a reset of the positions of a stopped group, run by Koncierge, does not move
#     the last advance; 5 minutes after the last commit (the floor of the window, a constant of the
#     code: the run waits for it) the group is inactive and told stopped with lag; on caps it is
#     also indiscernible, on main (the stream) it is not;
#   - a reset to the latest of that stopped group (an operator who skips the backlog) must not make it
#     active again.
#
#   recette/pass-groups.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker and Go, and the images already here (never pulled). Each image is a pass of about 12
# minutes (the window of 5 minutes is in it), one after the other; the bench is four JVMs of 256 MB at
# most, and the tests run at nice 15. The bench is shared with the other passes of the bench offsets:
# the script waits for /tmp/kc-banc-offsets.lock, then for one of the two places of the machine
# (/tmp/kc-banc-slot-1.lock, -2). Environment: KONCIERGE_PASS_DIR is the working directory
# (/tmp/koncierge-pass-groups: one log per image stays there). The lines "fact:" of the test are
# printed after each pass. Whatever happens, the bench is removed at the end. Exit status 0 when
# every test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-groups}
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
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 40m -v \
		-run '^TestManualAssignmentOnARealKafka$' ./recette/ > "$log" 2>&1 || status=$?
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
