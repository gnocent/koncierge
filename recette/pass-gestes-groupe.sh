#!/usr/bin/env bash
# The gestures on a group of the lot B2a of the v29 (jump, relative reset, reset to a date, positions and partitions by
# hand, the refusals, the journal and its restoration), on a real Kafka, by the API alone, on the bench banc-consoles/offsets
# (four brokers in KRaft). The oracle is Kafka itself (kafka-consumer-groups --describe, the commits of its tool):
#   - the preview writes nothing; each partition of the plan stands at its `new` once run, and the others have not moved;
#   - beyond the end of the log, a group that reads and a commit from elsewhere between the preview and the launch are refused
#     (the last one plan_stale), nothing is written; the journal holds the gesture and offsets.restore gives the positions back.
# The tests are TestGesteSaut, TestGesteRelatif and TestGesteGardes (recette/gestes_test.go); the lines "fact:" are the findings.
#
#   recette/pass-gestes-groupe.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# It takes /tmp/kc-banc-offsets.lock and one of the two places /tmp/kc-banc-slot-1.lock and -2.lock, runs at nice 15 and
# removes the bench at the end; the images are never pulled; the 12-broker bench is not started. Exit status 0 when every
# test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-gestes}
images=("$@")
# The bench of this pass is the only one with these names: wait for its lock, then for a place on the machine.
exec 9> /tmp/kc-banc-offsets.lock
if ! flock -n 9; then echo "waiting for the bench offsets..."; flock 9; fi
slot=
while [ -z "$slot" ]; do
	for n in 1 2; do
		exec 8> "/tmp/kc-banc-slot-$n.lock"
		if flock -n 8; then slot=$n; break; fi
		exec 8>&-
	done
	[ -n "$slot" ] || { echo "waiting for a place on the machine..."; sleep 20; }
done
echo "bench offsets, place $slot"
test_name=${KC_TEST_NAME:-'^TestGeste'}
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
mkdir -p "$work"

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
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 30m -v \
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
