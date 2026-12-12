#!/usr/bin/env bash
# Item 9 of the v16 (C9.F), the case S13, on real brokers: how long after a broker is stopped does the webhook receive the
# notification of its loss, with the settings that Koncierge has by default (alerts.min_duration 2 min). The bench is the one of
# the collects (banc-consoles/collect, built by the test: two brokers of Kafka in KRaft, node 1 broker and controller, node 2 broker
# only, a traffic of 2,000 messages a second on a topic of replication factor 2). The test is TestAlertDelayBrokerStopped
# (recette/alert_delay_test.go): a Koncierge with no setting but the webhook (a receiver in the process of the test) reads both
# brokers; the node 2 is stopped (docker stop); the test dates, from the stop command, the node gone from the metadata of Kafka, the
# problem broker_lost in the API of Koncierge, and the notification received by the webhook. The delays are the "fact:" lines.
#
#   recette/pass-alertdelay.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#                                               (a bare version, 3.9.2, stands for apache/kafka:3.9.2)
#   recette/pass-alertdelay.sh s12 [image ...]  the case S12 (a producer at a steady rate stops, alerts.producer_silent.silence 5m,
#                                               the rest by default): TestAlertDelayProducerSilent (recette/alert_delay_s12_test.go) on
#                                               the bench of the offsets (four brokers, banc-consoles/offsets), which holds
#                                               /tmp/kc-banc-offsets.lock instead of the one of the collects; no jar of agent needed.
#                                               The topic is usually active by a week of history written into the store before
#                                               Koncierge starts (as the pass of the topics does). About 15 minutes per image.
#
# Needs docker and Go, and the images already here (never pulled): the image of Kafka, prom/node-exporter:v1.8.2 (the bench starts
# it, it is not read) and the jars of the agents of the bench (banc-consoles/collect/agents or KC_AGENTS_DIR, not in git; see
# pass-collect.sh). About 8 minutes per image (S12: the image of Kafka alone is needed). The script holds the lock of the bench
# (/tmp/kc-banc-collect.lock, the same as pass-collect.sh; S12: /tmp/kc-banc-offsets.lock, as pass-topics.sh) and one place of two
# for a bench on the machine (/tmp/kc-banc-slot-1.lock or -2, the one that is free, else it waits): do not wrap it in flock. The test runs at nice 15 and builds its own copy of the binary of Koncierge (TestMain).
# KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-alertdelay: one log per image stays there). Whatever happens,
# the bench is removed at the end (the containers kc-collect-*, their data, the network; S12: the bench of the offsets, down -v).
# The logs of S12 are named <image>-s12.log. Exit status 0 when the test passed on
# every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-alertdelay}
# s13 (a broker stopped, the default) or s12 (a producer stopped): the bench, its lock and the test follow.
case "${1:-}" in
	s12)
		case_=s12
		shift
		;;
	*) case_=s13 ;;
esac
images=()
for a in "$@"; do
	if [[ "$a" =~ ^[0-9]+(\.[0-9]+)*$ ]]; then images+=("apache/kafka:$a"); else images+=("$a"); fi
done
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
node_image=prom/node-exporter:v1.8.2
mkdir -p "$work"

for tool in docker; do
	command -v "$tool" > /dev/null || {
		echo "$tool is required"
		exit 2
	}
done
if [ "$case_" = s13 ]; then
	# The jars are not in git: a worktree has none, the main checkout does.
	agents=${KC_AGENTS_DIR:-banc-consoles/collect/agents}
	for jar in jmx_prometheus_javaagent-1.0.1.jar jolokia-agent-1.7.2.jar jolokia-agent-2.6.3.jar; do
		[ -f "$agents/$jar" ] || {
			echo "the agent $jar is not in $agents (KC_AGENTS_DIR): it is not in git"
			exit 2
		}
	done
	export KC_AGENTS_DIR=$agents
	lock=/tmp/kc-banc-collect.lock
	test_name=TestAlertDelayBrokerStopped
	timeout=25m
	need_images=("$node_image")
else
	lock=/tmp/kc-banc-offsets.lock
	test_name=TestAlertDelayProducerSilent
	timeout=40m
	need_images=()
fi

exec 9> "$lock"
flock 9
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() {
	if [ "$case_" = s13 ]; then
		docker rm -fv kc-collect-b1 kc-collect-b2 kc-collect-node1 kc-collect-node2 > /dev/null 2>&1 || true
		docker network rm kc-collect-net > /dev/null 2>&1 || true
	else
		docker ps -aq --filter name=^kc-offsets-c | xargs -r docker rm -f > /dev/null 2>&1 || true
		docker compose -f banc-consoles/offsets/compose.yaml down -v > /dev/null 2>&1 || true
	fi
}
trap bench_down EXIT

rows=()
fails=0
for image in "${images[@]}"; do
	missing=""
	for need in "$image" "${need_images[@]}"; do
		if ! docker image inspect "$need" > /dev/null 2>&1; then missing=$need; fi
	done
	if [ -n "$missing" ]; then
		echo "$missing is not here, and images are never pulled"
		rows+=("$image|MISSING")
		fails=$((fails + 1))
		continue
	fi
	log="$work/$(tr '/:' '--' <<< "$image")$([ "$case_" != s12 ] || echo -s12).log"
	echo
	echo "=== $image ==="
	bench_down
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout "$timeout" -v \
		-run "^${test_name}\$" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^(--- |ok|FAIL|PASS)' "$log" || true
	echo "findings:"
	grep -E '^ +alert_delay[a-z0-9_]*_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +alert_delay[a-z0-9_]*_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 30 || true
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
