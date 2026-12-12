#!/usr/bin/env bash
# Items C0 and C8 (b) of the v19, criterion 9: a topic deleted and made again while a
# consumer stays connected, observed on a real Kafka, on the bench banc-consoles/offsets (one Koncierge,
# two clusters of the bench: main with the stream of __consumer_offsets, caps with consumer_offsets: false).
# The test is TestRecreatedTopicOnARealKafka (recette/recreated_test.go). For each variant of the member
# (franz-go classic, Java classic by kafka-console-consumer.sh, and on 4.x both again on the consumer
# protocol of KIP-848), side by side on topics and groups of their own: a topic written to, a group g1 with
# a member that reads and commits; the topic is deleted and made again (same name, same partitions, another
# identifier) and written to again; for 7 minutes and a half, every 12 s, what Kafka says (members and their
# assignments, positions of the group, ends of the log) and what Koncierge says (page of the group, reading
# of the topic, problems, commits seen by the stream) are read; a group g2 that joins 30 s after the
# recreation is the witness of a group that has just joined. The test ASSERTS, on the problems that Koncierge
# serves for both clusters (kind group_no_position): none before the grace of 5 minutes; for franz-go the
# problem is raised after it (within a minute) and names the group and the topic, then the remedy of the help
# text is played (the member stopped, a new one of the group started): its positions come back and the problem
# falls within 90 s; for the Java consumers and the witness, never signalled (the limit, fixed by the test).
#
#   recette/pass-recreated.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker and Go, and the images already here (never pulled). Each image is a pass of about 12
# minutes, one after the other; the bench is four JVMs of 256 MB at most (and up to two JVMs of 128 MB
# for the Java consumers), and the tests run at nice 15. The bench is shared with the other passes of
# the bench offsets: the script waits for /tmp/kc-banc-offsets.lock, then for one of the two places of the
# machine (/tmp/kc-banc-slot-1.lock, -2). Environment: KONCIERGE_PASS_DIR is the working directory
# (/tmp/koncierge-pass-recreated: one log per image stays there, with every reading, the lines "sample:").
# The lines "fact:" of the test are printed after each pass. Whatever happens, the bench is removed at the
# end. Exit status 0 when every test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-recreated}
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
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 30m -v \
		-run '^TestRecreatedTopicOnARealKafka$' ./recette/ > "$log" 2>&1 || status=$?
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
