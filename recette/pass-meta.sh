#!/usr/bin/env bash
# Criterion 6 of the v11 (lot 2), on a real Kafka: Koncierge reads the log of the metadata
# (__cluster_metadata) of the controllers and dates the events of its captures at the time of the
# record that tells them. The bench is banc-consoles/meta (four brokers in KRaft, three of them
# controllers whose listener is SASL PLAIN, the fourth a broker only, ACLs on); Koncierge has the
# section controller and a topology interval of 15 s. The test is TestMetaLogOnARealKafka
# (recette/meta_test.go), in subtests of one bench:
#   - topic created, topic configuration, broker configuration, topic deleted: each is an event
#     that is exact (ts_lo = ts_hi) and within 1 s of the gesture (the time of the request and the
#     time of its answer);
#   - a controlled stop of the broker 4: broker_left, exact, within 1 s of the first Metadata (read
#     every 100 ms by the test) that no longer lists the broker; its start is told;
#   - the broker 4 paused with writes going on, long enough for a capture to see the ISR shrunk
#     (the broker is not isolated): isr_shrunk, exact, within 1 s of the first Metadata that shows it;
#   - a flap: the same pause, right after a capture and lifted before the next one: the journal has
#     one isr_shrunk, exact, with returned_after_ms, and no isr_expanded;
#   - a topic created then deleted between two captures: topic_created and topic_deleted, exact;
#   - the leader of the quorum restarted while the reader reads: the reader goes through its states
#     (told), is live again, no gap, and the log still dates what follows;
#   - the account "reader" with no right, then ClusterAction only, then Describe only, then both:
#     the problem metadata_log_unreadable is raised, koncierge check fails on its line controller
#     and names the right that is missing, the events are bounded as in the v10; the right given,
#     the problem falls (the reader retries a refusal every minute) and the events are exact again.
#
#   recette/pass-meta.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#   recette/pass-meta.sh dedicated [image ...]
#       the v15 (C5): a cluster with a dedicated KRaft controller (banc-consoles/meta/compose.dedicated.yaml:
#       controller 3000, brokers 1 to 3), test TestDedicatedControllerOnARealKafka (recette/meta_dedicated_test.go):
#       no broker_lost at rest, then a broker stopped is broker_lost, and it alone.
#
#   recette/pass-meta.sh dedicated3 [image ...]
#       the same with three dedicated controllers (compose.dedicated3.yaml, project kc-metad3), test
#       TestDedicated3ControllersOnARealKafka: what DescribeQuorum gives for the voters that follow, no
#       broker_lost at rest, a follower controller stopped is broker_lost of its id within 90 s, and
#       nothing once it is back (default image here: apache/kafka:4.4.0).
#
#   recette/pass-meta.sh downtime [image ...]
#       the v21 (A1, T3.3), closed in the v23 (23-2, T3.30): Koncierge killed during an incident, with the
#       reading of the log on; while it is down a topic is created and the broker 4 stopped; it is started
#       again on its data. Test TestMetaDowntimeOnARealKafka (recette/meta_downtime_test.go): topic_created,
#       broker_left and isr_shrunk of the downtime are exact and within 1 s of their gesture (the restart
#       reads the log again from the position that the last capture kept); the stop is told by one
#       collection_gap; the reader is live again with no gap; an event produced after the resumption is
#       exact and within 1 s of its gesture too.
#
#   recette/pass-meta.sh tls [image ...]
#   recette/pass-meta.sh mtls [image ...]
#       the v21 (A2, T15.2): the listener CONTROLLER of the bench is TLS (compose.tls.yaml, the certificates
#       made by banc-consoles/meta/certs.sh), then TLS with a client certificate demanded. Tests
#       TestMetaTLSOnARealKafka and TestMetaMTLSOnARealKafka (recette/meta_tls_test.go): the log is read, a topic
#       created and a broker_left are exact and within 1 s of their gesture; in mTLS a Koncierge without a
#       certificate raises metadata_log_unreadable and koncierge check fails on its line controller.
#
# The pass takes /tmp/kc-banc-meta.lock and one of the two places /tmp/kc-banc-slot-1.lock and -2.lock.
#
# Needs docker and Go, and the images already here (never pulled). Each image is a pass of about
# 15 minutes, one after the other; the bench is four JVMs of 256 MB at most, and the tests run at
# nice 15 (the workstation is limited by its CPU). The tests build their own copy of the binary of
# Koncierge in a temporary directory (TestMain), so neither bin/koncierge nor make build is
# needed. Environment: KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-meta: one
# log per image, and per mode but the first, stays there). The lines "fact:" of the test, the findings of the run (the gap of each
# event to its gesture, the states of the reader), are printed after each pass. Whatever happens,
# the bench is removed at the end. Exit status 0 when every test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-meta}
mode=classic
if [ "${1:-}" = dedicated ]; then mode=dedicated; shift; fi
if [ "${1:-}" = dedicated3 ]; then mode=dedicated3; shift; fi
if [ "${1:-}" = downtime ]; then mode=downtime; shift; fi
if [ "${1:-}" = tls ]; then mode=tls; shift; fi
if [ "${1:-}" = mtls ]; then mode=mtls; shift; fi
images=("$@")
exec 9> /tmp/kc-banc-meta.lock
flock 9
if exec 8> /tmp/kc-banc-slot-1.lock && flock -n 8; then :; elif exec 8> /tmp/kc-banc-slot-2.lock && flock -n 8; then :; else
	exec 8> /tmp/kc-banc-slot-1.lock
	flock 8
fi
compose=banc-consoles/meta/compose.yaml
test_name='^TestMetaLogOnARealKafka$'
if [ "$mode" = dedicated ]; then
	compose=banc-consoles/meta/compose.dedicated.yaml
	test_name='^TestDedicatedControllerOnARealKafka$'
fi
if [ "$mode" = dedicated3 ]; then
	compose=banc-consoles/meta/compose.dedicated3.yaml
	test_name='^TestDedicated3ControllersOnARealKafka$'
fi
if [ "$mode" = downtime ]; then test_name='^TestMetaDowntimeOnARealKafka$'; fi
if [ "$mode" = tls ]; then test_name='^TestMetaTLSOnARealKafka$'; fi
if [ "$mode" = mtls ]; then test_name='^TestMetaMTLSOnARealKafka$'; fi
if [ ${#images[@]} -eq 0 ]; then
	if [ "$mode" = dedicated3 ]; then images=(apache/kafka:4.4.0); else images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
fi
mkdir -p "$work"

bench_down() {
	docker ps -aq --filter name=^kc-meta- --filter name=^kc-metad- --filter name=^kc-metad3- | xargs -r docker rm -f > /dev/null 2>&1 || true
	docker compose -f "$compose" down -v > /dev/null 2>&1 || true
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
	log="$work/$(tr '/:' '--' <<< "$image")$([ "$mode" = classic ] || echo "-$mode").log"
	echo
	echo "=== $image ==="
	bench_down
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 45m -v \
		-run "$test_name" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E '^ +[a-z_]+_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +[a-z_]+_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 40 || true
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
