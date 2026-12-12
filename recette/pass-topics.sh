#!/usr/bin/env bash
# Criteria 5 and 7 of the v16, on a real Kafka: the columns of the topics and the producers, on the bench
# banc-consoles/offsets with the check of the retention every 5 s (compose.topics.yaml, up-topics.sh; the
# existing compose is not touched). One Koncierge reads the cluster every 2 s; the oracles are Kafka itself:
#   - S12, the silent topic: a topic usually active (a week of history written into the store of Koncierge
#     before it starts: a week does not wait at the bench) written to at 5 messages a second, with alerts.
#     producer_silent set to a silence of 2m and a min_rate of 0.5: its producer stops, the problem
#     producer_silent is raised about 2 minutes after the last message and the list says "silent", the
#     producer writes again and it is resolved; a second topic, stopped with it and covered by an exception
#     silence: 0, raises nothing;
#   - the columns: last_write against the timestamp of the last message read in the partitions, mean_size
#     against the sizes of the logs over the messages, purge_rate (retention.ms of 20 s) against the start
#     offsets of Kafka over the points of its series, a compacted topic with neither mean size nor purge;
#   - the producers of each partition against DescribeProducers (an idempotent producer on 3 partitions, a
#     transactional one that leaves a transaction open on one); the broker that leads that partition (a topic
#     of one replica by partition) stopped: that partition alone loses its producers.
#
#   recette/pass-topics.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker and Go, and the images already here (never pulled). Each image is a pass of about 15
# minutes, one after the other; the bench is four JVMs of 256 MB at most, and the tests run at nice 15. The
# bench is shared with the other passes of the bench offsets: the script waits for
# /tmp/kc-banc-offsets.lock, then for one of the two places of the machine (/tmp/kc-banc-slot-1.lock, -2).
# Environment: KC_PASS_RUN is the -run of the test (default the v16 pass; the lot C2a of the v30 plays
# '^(TestTopicsC2Sonde|TestTopicsC2Retention)$', the lot C3a of the v31 '^(TestTopicsC3Sonde|TestTopicsC3Purge)$'); KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-topics: one log per image
# stays there). The lines "fact:" of the test are printed after each pass. Whatever happens, the bench is
# removed at the end. Exit status 0 when every test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-topics}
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
		-run "${KC_PASS_RUN:-^TestTopicsV16OnARealKafka\$}" ./recette/ > "$log" 2>&1 || status=$?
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
