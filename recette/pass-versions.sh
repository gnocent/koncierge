#!/usr/bin/env bash
# The v15 (C2): the stream of __consumer_offsets, version by version of Kafka. For each image, one
# broker (KRaft, combined, the container kc-versions-<version>), the stream of Koncierge started on it
# before the scenario of internal/offsetstream/testdata/record (classic groups, a static member, a
# group deleted, a group of the consumer protocol from Kafka 4), then the checks of
# TestOffsetStreamOnARealVersion (recette/versions_test.go): the stream is live at the end, with no
# error and no gap; it read every record the topic gained; no unknown version of a key, of a commit or
# of a group; its commits are those of the recording.
#   - from 4.2 (share.version and streams.version finalized by default: probed on 4.0.2, 4.1.2, 4.2.2 and
#     4.3.2), a share group and a streams group (WordCountDemo with group.protocol=streams, in the glibc
#     JVM of the registry image) are added to the scenario; 4.1.2 has the share groups switched off by
#     default (share.version 0) and no streams groups, 4.0.2 neither;
#   - the recording is kept in internal/offsetstream/testdata/kafka-<version>.jsonl (and .expected.json), and
#     the tests of the package read them again, offline, at the end of the pass.
#
#   recette/pass-versions.sh [version ...]     default: 3.7.2 3.8.1 4.0.2 4.1.2 4.2.2 4.3.2
#
# Takes /tmp/kc-banc-versions.lock and one of the two places /tmp/kc-banc-slot-1.lock and -2.lock. Images
# apache/kafka:<version> must be here (never pulled). Everything at nice 15; the container is removed at
# the end, whatever happens. KC_VERSIONS_KEEP=0 keeps nothing. The lines "fact:" are printed after each pass.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
versions=("$@")
if [ ${#versions[@]} -eq 0 ]; then versions=(3.7.2 3.8.1 4.0.2 4.1.2 4.2.2 4.3.2); fi
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-versions}
mkdir -p "$work"

exec 9> /tmp/kc-banc-versions.lock
flock 9
if exec 8> /tmp/kc-banc-slot-1.lock && flock -n 8; then :; elif exec 8> /tmp/kc-banc-slot-2.lock && flock -n 8; then :; else
	exec 8> /tmp/kc-banc-slot-1.lock
	flock 8
fi

cleanup() { docker ps -aq --filter name=^kc-versions- | xargs -r docker rm -f > /dev/null 2>&1 || true; }
trap cleanup EXIT

rows=()
fails=0
for v in "${versions[@]}"; do
	image="apache/kafka:$v"
	if ! docker image inspect "$image" > /dev/null 2>&1; then
		echo "$image is not here, and images are never pulled"
		rows+=("$v|MISSING")
		fails=$((fails + 1))
		continue
	fi
	extras=""
	case "$v" in 4.[2-9].* | 4.[1-9][0-9].* | [5-9].*) extras=1 ;; esac
	log="$work/$v.log"
	echo
	echo "=== Kafka $v ==="
	cleanup
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image KC_VERSIONS_EXTRAS=$extras KC_VERSIONS_KEEP=${KC_VERSIONS_KEEP:-1} nice -n 15 go test -tags bench -count=1 -timeout 20m -v \
		-run '^TestOffsetStreamOnARealVersion$' ./recette/ > "$log" 2>&1 || status=$?
	cleanup
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	grep -E '^ +[a-z_0-9]+_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +[a-z_0-9]+_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z_0-9]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 20 || true
		rows+=("$v|FAIL ($((SECONDS - start)) s)")
		fails=$((fails + 1))
	else
		rows+=("$v|PASS ($((SECONDS - start)) s)")
	fi
done

if [ "${KC_VERSIONS_KEEP:-1}" = 1 ]; then
	echo
	echo "=== the recordings, read again offline ==="
	if nice -n 15 go test -count=1 ./internal/offsetstream/ > "$work/offline.log" 2>&1; then
		echo "ok: go test ./internal/offsetstream/"
	else
		tail -n 30 "$work/offline.log"
		fails=$((fails + 1))
	fi
fi

echo
echo "=== result ==="
for row in "${rows[@]}"; do printf '%-10s %s\n' "${row%%|*}" "${row#*|}"; done
exit $((fails > 0 ? 1 : 0))
