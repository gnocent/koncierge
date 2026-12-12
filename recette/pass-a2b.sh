#!/usr/bin/env bash
# Lot A2b of the v32, the passes of the bench (steps 0 to 1). On a real Kafka, one image after the other:
#   recette/pass-a2b.sh departures [image ...]   how a broker leaves (TestA2bDepartures): the records of the
#       metadata log for a clean stop (leading or not), a kill, a kill during the stop, a kill and a quick
#       start; DescribeQuorum's last fetch of the node 4; lines "fact:" printed at the end.
#   recette/pass-a2b.sh logdirs [image ...]     the log directories in the registration of a broker that comes back
#       (TestA2bLogDirs, node 4 with two directories, compose.jbod.yaml): kept, emptied, gone, unreadable.
# Default images: apache/kafka:3.9.2 apache/kafka:4.4.0. Images are never pulled. The bench is removed
# at the end, whatever happens.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-a2b}
mode=${1:-}
[ -n "$mode" ] || { echo "usage: $0 departures|logdirs [image ...]"; exit 2; }
shift
images=("$@")
[ ${#images[@]} -gt 0 ] || images=(apache/kafka:3.9.2 apache/kafka:4.4.0)
case "$mode" in
logdirs) test_name='^TestA2bLogDirs$' ;;
departures) test_name='^TestA2bDepartures$' ;;
*) echo "unknown pass $mode"; exit 2 ;;
esac
exec 9> /tmp/kc-banc-meta.lock
flock 9
mkdir -p "$work"
bench_down() {
	docker ps -aq --filter name=^kc-meta- | xargs -r docker rm -f > /dev/null 2>&1 || true
	docker compose -f banc-consoles/meta/compose.yaml down -v > /dev/null 2>&1 || true
}
trap bench_down EXIT
fails=0
for image in "${images[@]}"; do
	docker image inspect "$image" > /dev/null 2>&1 || { echo "$image is not here"; fails=$((fails + 1)); continue; }
	log="$work/$(tr '/:' '--' <<< "$image")-$mode.log"
	echo "=== $image ==="
	bench_down
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 45m -v -run "$test_name" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +[a-z0-9_]+_test.go:[0-9]+: /  /' || true
	if [ $status -ne 0 ]; then grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 30 || true; fails=$((fails + 1)); fi
done
exit $((fails > 0 ? 1 : 0))
