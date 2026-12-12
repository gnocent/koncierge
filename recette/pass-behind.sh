#!/usr/bin/env bash
# C6.F of the v15 on a real Kafka: the bounds of the delay in seconds hold the truth. Koncierge reads
# the bench banc-consoles/offsets (four brokers in KRaft) while the test plays the scenarios S1 to S4
# and S10 of the market (see recette/behind_test.go):
#   - S1: a production in bursts minutes apart, a consumer that keeps up and one that does not;
#   - S2: a consumer stopped while the production goes on;
#   - S3: a consumer stopped, then the production stopped, and a consumer that stays;
#   - S4: a consumer that commits every three minutes;
#   - S10: groups empty for a long time, one of them with its messages gone from the log.
# The oracle is the timestamp (LogAppendTime) of the message at the offset the group has committed,
# read in Kafka by the test; at every measure it must be within the bracket Koncierge gives. The width
# of the brackets, by scenario and image, comes out as "fact: WIDTH" lines.
#
#   recette/pass-behind.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker and Go and the images already here (never pulled). A pass is about 14 minutes by image
# (three minutes of messages for S10, then nine minutes of scenarios). The bench is the one of
# pass-offsets.sh, with fixed ports and names: the script holds /tmp/kc-banc-offsets.lock and one of
# the two places of the machine (/tmp/kc-banc-slot-1.lock or -2) for the whole run, and waits for
# them. The tests run at nice 15 and build their own binary of Koncierge (TestMain). Environment:
# KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-behind: one log per image stays
# there). Whatever happens, the bench is removed at the end. Exit status 0 when every pass passed.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-behind}
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
mkdir -p "$work"

# The bench of this pass is the only one with these names: wait for its lock, then for a place.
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

bench_down() {
	docker ps -aq --filter name=^kc-offsets-c | xargs -r docker rm -f > /dev/null 2>&1 || true
	docker compose -f banc-consoles/offsets/compose.yaml down -v > /dev/null 2>&1 || true
}
trap bench_down EXIT

rows=()
fails=0
for image in "${images[@]}"; do
	# Shorthand: 4.4.0 for apache/kafka:4.4.0.
	case "$image" in */*) ;; *) image="apache/kafka:$image" ;; esac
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
		-run '^TestBehindOnARealKafka$' ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "width of the bounds:"
	grep -E '^ +[a-z_]+_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +[a-z_]+_test.go:[0-9]+: fact: /  /' || true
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
