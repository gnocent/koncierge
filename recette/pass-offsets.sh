#!/usr/bin/env bash
# Criteria 6 and 7 of the v9, on a real Kafka, in WSL: Koncierge reads __consumer_offsets and dates
# a broker that left, on the bench banc-consoles/offsets (four brokers in KRaft, three of them
# controllers, ACLs, a SASL listener):
#   - a rebalance caused on a classic group (a member that arrives while the first is slow to give
#     its partitions up, then one that leaves): the group_rebalanced events say the generation, the
#     members that came and went and the duration like Kafka does (DescribeGroups, and the
#     generation the clients hold), at their date (to the second), once, and none of the
#     group_state_changed / group_members_changed that the captures deduce for the same changes;
#   - 500 commits of a consumer are counted 500 by GET /groups/{name}/commits, and the last commit
#     of each partition is the offset that Kafka holds (OffsetFetch), at its time;
#   - a cluster without any group (the internal topic does not exist yet): the stream waits, and is
#     live seconds after the first group commits;
#   - an account without Read on __consumer_offsets: the state is denied, the commits come from the
#     captures, `koncierge check` says the fallback and exits 0; the right given, the stream is live
#     again within 5 minutes (Kafka itself says whether the account can fetch, as the oracle);
#   - a group of the consumer protocol of KIP-848 (4.x only): not told by the stream, deduced, what
#     Koncierge shows is written down;
#   - Koncierge killed and started again on its data while the group lives (a rebalance while it is
#     down, one after): none told twice, none lost;
#   - the controller: a topic created and a configuration changed come out of the captures at the
#     time of the capture; an observer killed and a voter stopped are dated by their last fetch
#     (last_fetch in the details), the quorum keeps an observer about 300 s and a voter for ever;
#   - the CPU of the process of Koncierge reading about 4,000 commits a second for two minutes,
#     and the commits read are the commits written.
#
#   recette/pass-offsets.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#   recette/pass-offsets.sh downtime [image ...]
#       the v15 (C3), a pass of its own (about 5 minutes an image): Koncierge killed during an incident
#       (a group stops, a broker stops, a topic is created and another changed), started again on its
#       data; TestKonciergeStoppedDuringAnIncident (recette/offsets_scenarios_test.go) checks the problems,
#       the bounds of the events, the lag of the group, and tells what the views and the journal declare of
#       the stop itself.
#   recette/pass-offsets.sh partial [image ...]
#       the v21 (T8.4), a pass of its own (about 3 minutes an image): three groups aligned on a fourth in one action
#       through /actions, one of them refused by an ACL Deny; TestResetOfSeveralGroupsRefusedForOneByAnACLOnARealKafka
#       (recette/reset_partial_test.go) checks that the partial failure is said (the answer, the audit trail), that
#       Kafka holds the positions of the source on the two groups written and the old ones on the third, and that the
#       restoration, the Deny lifted, gives back the positions of before (kafka-consumer-groups --describe).
#
# The pass takes /tmp/kc-banc-offsets.lock and one of the two places /tmp/kc-banc-slot-1.lock and -2.lock.
#
# Needs docker and Go, and the images already here (never pulled). Each image is a pass of about 17
# minutes, one after the other (waits of 5 minutes are in it: the retry of a refused stream, the
# observer that stays in the quorum); the bench is four JVMs of 256 MB at most, and the tests run
# at nice 15 (the workstation is limited by its CPU). The tests build their own copy of the binary
# of Koncierge in a temporary directory (TestMain), so neither bin/koncierge nor make build is
# needed. Environment: KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-offsets:
# one log per image stays there). The lines "fact:" of the test, the findings of the run, are
# printed after each pass. Whatever happens, the bench is removed at the end. Exit status 0 when
# every test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-offsets}
mode=classic
if [ "${1:-}" = downtime ] || [ "${1:-}" = partial ]; then mode=$1; shift; fi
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
test_name='^TestConsumerOffsetsOnARealKafka$'
if [ "$mode" = downtime ]; then test_name='^TestKonciergeStoppedDuringAnIncident$'; fi
if [ "$mode" = partial ]; then test_name='^TestResetOfSeveralGroupsRefusedForOneByAnACLOnARealKafka$'; fi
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
