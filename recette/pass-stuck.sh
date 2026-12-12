#!/usr/bin/env bash
# Criteria 2 and 3 of the v16 (a group stuck, a rewind of positions), on a real Kafka, on the bench
# banc-consoles/offsets (one Koncierge, two clusters of the bench: main with the stream of
# __consumer_offsets, caps with consumer_offsets: false). The test is TestStuckAndRewindOnARealKafka
# (recette/stuck_test.go); its scenarios run side by side, on topics and groups of their own:
#   - S6: a member that goes on polling and commits the same offset every 5 s (then one that commits
#     nothing), the topic written to, is group_stuck with the verdict stuck once the window of 5 minutes
#     has passed since its last advance (never before), on main and on caps; resumed, it is healthy again;
#   - a group that reads slower than the topic is written to is slow, never stuck;
#   - S4: a member that commits every 4 minutes is neither stuck nor stopped (10 minutes);
#   - S7: a reset to the earliest by kafka-consumer-groups is the event offsets_rewound "outside" and the
#     consumer started again is read at its speed; a reset by Koncierge is the event "by koncierge" with
#     its audit entry; a commit 1000 past the end is offset_beyond_end, beyond_end on the positions and a
#     verdict that is not healthy; a group up to date under 600 msg/s is never beyond the end.
#
#   recette/pass-stuck.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#   recette/pass-stuck.sh tx [image ...]
#       the v21 (T4.7), a pass of its own (about 10 minutes an image): a producer with a transactional id leaves a
#       transaction open for longer than the window of 5 minutes; TestStuckBehindAnOpenTransactionOnARealKafka
#       (recette/stuck_tx_test.go) checks that a consumer of read_committed that stands at the last stable offset (the
#       first offset of the open transaction, by kafka-transactions) is not told stuck, on the stream and on the
#       captures alone, and that a witness that stands a few messages below it is.
#
# Needs docker and Go, and the images already here (never pulled). Each image is a pass of about 14
# minutes (the window of 5 minutes and the 10 minutes of S4 are in it), one after the other; the bench is
# four JVMs of 256 MB at most, and the tests run at nice 15. The bench is shared with the other passes of
# the bench offsets: the script waits for /tmp/kc-banc-offsets.lock, then for one of the two places of the
# machine (/tmp/kc-banc-slot-1.lock, -2). Environment: KONCIERGE_PASS_DIR is the working directory
# (/tmp/koncierge-pass-stuck: one log per image stays there). The lines "fact:" of the test are printed
# after each pass. Whatever happens, the bench is removed at the end. Exit status 0 when every test passed
# on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-stuck}
mode=classic
if [ "${1:-}" = tx ]; then mode=tx; shift; fi
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
# Bare versions are the images of Kafka here: 3.9.2 is apache/kafka:3.9.2.
for i in "${!images[@]}"; do
	case "${images[$i]}" in */*) ;; *) images[$i]="apache/kafka:${images[$i]}" ;; esac
done
test_name='^TestStuckAndRewindOnARealKafka$'
if [ "$mode" = tx ]; then test_name='^TestStuckBehindAnOpenTransactionOnARealKafka$'; fi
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
	log="$work/$(tr '/:' '--' <<< "$image")$([ "$mode" != tx ] || echo -tx).log"
	echo
	echo "=== $image ==="
	bench_down
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 40m -v \
		-run "$test_name" ./recette/ > "$log" 2>&1 || status=$?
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
