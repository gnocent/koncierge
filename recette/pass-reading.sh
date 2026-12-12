#!/usr/bin/env bash
# Criterion 8 of the v19 (C8, part a): an incomplete reading of the cluster is told, and no plan is computed on it,
# on real brokers. The bench is written by the test (recette/reading_test.go, TestIncompleteReadingOnARealKafka): a
# KRaft cluster of one dedicated controller and four brokers (replication factor 2), one Koncierge that reads every
# 2 s, and the truth taken apart, broker by broker, by metadata requests that each go to one broker only. The test:
#   - healthy and stable: with nothing made, Koncierge never says the reading incomplete, at the first reading (three
#     starts of the server) nor over a series of cycles, and no preview is refused. Under creations and deletions of
#     topics (two more first readings, a batch of ten deleted at once): how many times the problem is raised is
#     logged, not required to be nil (the plan of the v19, C8 and C1c: the brokers do disagree for a few ms around a
#     creation or a deletion, and the previews are then refused more widely, an accepted side effect that T3.18 of
#     the register keeps open); a preview that is refused while a creation or a deletion was in flight is counted and
#     told, one refused with the brokers in agreement and nothing in flight fails the test;
#   - really partial: a broker that serves fewer topics or partitions than the others know (it lags on the log of
#     the metadata). Made three ways, in turn, twice over: a broker paused (docker pause) while topics are made, then
#     resumed on a quarter of a CPU while the creations go on; two brokers restarted (docker restart) under a flood
#     of topics; a massive wave of creations while a broker is on a quarter of a CPU. At each cycle (a few dozen a
#     second): what Koncierge says (the problem reading_incomplete and its figures), what each broker says, and the
#     answer of a preview of placement.drain, of placement.rebalance and of offsets.clean;
#   - it claims that no preview was answered (200) on a reading that lacks topics that the brokers had known for
#     8 s (the partitions that the drain moves are counted against the truth), that the state falls when the
#     brokers agree and the previews pass again, and it COUNTS the partial readings it saw: it fails if it saw none
#     (a green run that saw nothing proves nothing), saying how many cycles it played. What a green run guarantees:
#     at least one partial reading was seen, and no plan was answered on a judgeable one. What it does not: that a
#     judgeable cycle (a broker lacking topics known for 8 s) happened, as the lag is not made at will; the test
#     says how many there were (the "JUDGEABLE" figure of its fact line), and a green run with 0 proves nothing
#     about the 8 s bound: three runs out of four have 0 to 2 (plan).
#
#   recette/pass-reading.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker and Go, and the images already here (never pulled). A pass is about 8 minutes per image, one after
# the other; five JVMs of 256 MB at most, the test at nice 15. The script holds the lock of its bench
# (/tmp/kc-banc-reading.lock) and one place of two for a bench on the machine (/tmp/kc-banc-slot-1.lock or -2): do
# not wrap it in flock. KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-reading: one log per image
# stays there). KC_READING_ROUNDS is how many times the three ways are played (default 2). The lines "fact:" of the
# test are printed after each pass. Whatever happens, the containers (kc-rd-*) and the network are removed at the
# end. Exit status 0 when the test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-reading}
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
# Bare versions are the images of Kafka here: 3.9.2 is apache/kafka:3.9.2.
for i in "${!images[@]}"; do
	case "${images[$i]}" in */*) ;; *) images[$i]="apache/kafka:${images[$i]}" ;; esac
done
mkdir -p "$work"

exec 9> /tmp/kc-banc-reading.lock
flock 9
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() {
	docker rm -f -v kc-rd-n1 kc-rd-n2 kc-rd-n3 kc-rd-n4 kc-rd-c > /dev/null 2>&1 || true
	docker network rm kc-rd-net > /dev/null 2>&1 || true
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
		-run '^TestIncompleteReadingOnARealKafka$' ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E '^ +reading_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +reading_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 40 || true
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
