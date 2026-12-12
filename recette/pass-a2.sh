#!/usr/bin/env bash
# The v31, lot A2, step 0, on a real Kafka: the keys of the listeners as DescribeConfigs rends them (the account "limited" and the
# super user), and a follower stopped two minutes under a steady write then started again (its size against the leader's, its
# OffsetLag), on the bench banc-consoles/offsets. The lines "fact:" are the findings. About 6 minutes an image.
#   recette/pass-a2.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
# Exit status 0 when the test passed on every image. Images are never pulled; the bench is removed at the end.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-a2}
images=("$@")
[ ${#images[@]} -gt 0 ] || images=(apache/kafka:3.9.2 apache/kafka:4.4.0)
mkdir -p "$work"
exec 9> /tmp/kc-banc-offsets.lock
flock 9
bench_down() {
	docker ps -aq --filter name=^kc-offsets-c | xargs -r docker rm -f > /dev/null 2>&1 || true
	docker compose -f banc-consoles/offsets/compose.yaml down -v > /dev/null 2>&1 || true
}
trap bench_down EXIT
fails=0
for image in "${images[@]}"; do
	if ! docker image inspect "$image" > /dev/null 2>&1; then
		echo "$image is not here, and images are never pulled"; fails=$((fails + 1)); continue
	fi
	log="$work/$(tr '/:' '--' <<< "$image").log"
	echo "=== $image ==="
	bench_down
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 20m -v \
		-run '^TestA2FactsOfListenersAndOfAReturningReplica$' ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" || true
	grep -E '^ +[a-z_0-9]+_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +[a-z_0-9]+_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		grep -E '^ +[a-z_0-9]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 20 || true
		fails=$((fails + 1))
	fi
done
exit $((fails > 0 ? 1 : 0))
