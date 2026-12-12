#!/usr/bin/env bash
# Criterion 4 of the v16 (item 2) on a real Kafka: the problem group_rebalancing and the field
# rebalances of a group, on the bench banc-consoles/offsets (one Koncierge that collects the cluster
# every 2 s, with the stream of __consumer_offsets). Three scenarios run side by side, one group each:
#   - loop: a classic group of 3 members, one restarts every 20 s (8 times): the problem is raised at
#     the 5th rebalance (source stream), the count of Koncierge is the count of the oracle (the
#     generations that the assignment callbacks of the consumers of franz-go saw), it stops rising when
#     the loop stops, and a calm group beside it is never raised;
#   - long: a classic group with a rebalance timeout of 6 min and a member that holds its partitions
#     longer: the rebalance lasts 6 min, the problem is raised by the duration (more than 5 min), with
#     few rebalances, and the duration Koncierge gives is the one Kafka lived;
#   - kip848 (Kafka 4.0 and later only; skipped on 3.9.2): a group of the consumer protocol
#     (kgo.ServerSideBalancer) with the same loop: raised by the gap of the group epoch (source epoch,
#     at least 10), which the oracle (ConsumerGroupDescribe polled every 250 ms) gives as well.
# The resolution of the problem is not played: the rebalances are judged over one hour.
#
#   recette/pass-rebalance.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker and Go, and the images already here (never pulled). Each image is a pass of about 9
# minutes (the long rebalance lasts 6), one after the other; the bench is four JVMs of 256 MB at most,
# and the tests run at nice 15. The bench is shared with the other passes of the bench offsets: the
# script waits for /tmp/kc-banc-offsets.lock, then for one of the two places of the machine
# (/tmp/kc-banc-slot-1.lock, -2). Environment: KONCIERGE_PASS_DIR is the working directory
# (/tmp/koncierge-pass-rebalance: one log per image stays there). The lines "fact:" of the test are
# printed after each pass. Whatever happens, the bench is removed at the end. Exit status 0 when
# every test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-rebalance}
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
		-run '^TestRebalancesOnARealKafka$' ./recette/ > "$log" 2>&1 || status=$?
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
