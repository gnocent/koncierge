#!/usr/bin/env bash
# Criteria 4 and 5 of the v9 (the metrics of the brokers and of the hosts), on real brokers and
# real agents: Koncierge reads the jmx_exporter (the rules of the project,
# bench/collect/jmx-exporter-kafka.yml) and Jolokia of real Kafka brokers, and the
# node_exporter of the machine. The bench is two brokers of Kafka (KRaft: the node 1 is a broker
# and a controller, the node 2 a broker only, so that the rule of Kafka 3.9 for the idle time of
# the request threads is tried on both), each with its two agents in its JVM, a traffic of 2,000
# messages a second on a topic of replication factor 2, two node_exporters (v1.8.2, on the
# machine: its network, its disks, its file systems) that stand for two hosts, and a load of the
# machine (two busy loops, a write to the disk, datagrams to the gateway) that the
# node_exporters measure. The oracle is the agents themselves, asked directly every 5 s by the
# test, and Kafka. In three phases:
#   1. the agents in the clear. Two clusters of Koncierge on the same brokers, one reading the
#      jmx_exporter, the other Jolokia: after three readings the 21 metrics of each broker (the
#      rates between two readings, the idle ratio of the request threads, the gauges, the 99th
#      percentiles, the CPU and the heap of the JVM) equal what the agent says, over the same
#      minute; the hosts (CPU, memory, each file system, disk and network card) equal their
#      node_exporter, each host is attached to its broker; the controller is told; koncierge
#      check has its lines; the figures go out by OTLP and to Elasticsearch (two receivers of the
#      test, in the process) with the values that the API gives at the date of each period;
#   2. the agents stop. The node 2 and the node_exporter of its host are stopped: the problems
#      agent_silent and host_agent_silent, the failed lines of koncierge check, and the
#      partitions under-replicated of the node 1, as Kafka itself counts them, in both sources;
#   3. the agents on https with a basic authentication. The node 2 starts again with the
#      jmx_exporter (httpServer: ssl, authentication) and Jolokia (protocol https, authMode basic)
#      secured by a CA of the run: Koncierge reads them and the figures equal the agents'; a wrong
#      password is told as refused (denied), a missing CA as a certificate that is not trusted,
#      the node 1, in the clear, as silent for an https cluster; the password is nowhere (answers,
#      log, data directory, koncierge check).
# Two trials of the v11 (robustness to a broker that goes silent) play between the phases 1 and 2, with both brokers alive:
#   1b. a broker goes mute (docker pause of the node 2; the controller has broker.session.timeout.ms at 60 s). For the first
#      minute it is still registered: the cycles of topology and of offsets of Koncierge end within a step (15 s) and a margin, the
#      broker has stale_since and values_at in the API of the brokers and the problem broker_mute, the broker that answers is never
#      stale and its data stay fresh (a topic written to all along). Past 60 s the broker is, or is not, fenced (a finding, told):
#      if it is, it leaves the metadata, broker_lost takes over and broker_mute is gone. After the unpause stale_since, broker_mute
#      and broker_lost go, and the bench is brought back (replicas in sync, preferred leaders, agents read again) for the phase 2;
#   1c. a replay across changes of leader: a topic of 3 partitions on both brokers (replicas [2 1] [1 2] [2 1], 120,000 messages
#      with sequential keys) is replayed by the topic.replay action of a Koncierge of its own, open to actions, into another topic.
#      The source is written in transactions of 2,000 messages, every tenth aborted (6 of 60), and 30 more messages are left in a
#      transaction that stays open on the partition 0, so that the last stable offset there is below the end, and that is committed
#      after. While the job runs the node 1 becomes the leader of every partition of both topics (the replicas reordered, the
#      preferred leaders elected, checked against the metadata of Kafka: a trial where the job ended before fails). Then the case of
#      the criterion C4 of the v11 (KIP-207, the new leader does not give its last stable offset), brought about on the real Kafka:
#      the job is paused by the test; the node 2 is made the leader of the source and messages are written to it without a pause
#      (outside the range of the job); the node 2 is frozen (docker pause) while they are, so that the node 1 holds data that its high
#      watermark does not cover; the node 1 is elected leader of the source by the controller alone, and answers OFFSET_NOT_AVAILABLE
#      to a ListOffsets in read_committed (told, with the answer) until the node 2, still counted in sync, leaves the in-sync replicas
#      (replica.lag.time.max.ms = 10 s, about 13 s) or comes back; the job is resumed, its client having the node 1 as leader of the
#      source in its cache (otherwise a request to the frozen node waits the 15 s of a step and the wait is over); the node 2 is let
#      go once the job went on, or 15 s after the first hold seen, 45 s at the most (the controller fences it at 60 s). The trial
#      fails if the job is never seen to hold ("is not available yet" or "went back behind the position": the test polls the job
#      every 100 ms), if it goes to another state than running then done (but paused by the test, which resumes it), or if the
#      target does not hold exactly the messages of the committed transactions, each key once, on its partition and in order
#      (read_committed), none of an aborted transaction, of the one that was open when the range was fixed, or written meanwhile.
#      The findings say when the job held and for how long, and what the node 1 answered. The bench is brought back (replicas in
#      sync, preferred leaders, agents of the node 2 read again) for the phase 2. The "went back behind the position" case cannot be
#      made by a healthy Kafka (the new leader answers OFFSET_NOT_AVAILABLE rather than a lower offset): it stays covered by the
#      fake broker of internal/replay (replay_lso_test.go).
# The trials of the later steps of the v9 (the reading of __consumer_offsets, the events of the
# controller) are added to recette/collect_test.go as methods of colRun, called from
# TestCollectOnARealKafka between its phases, and their names added to tests below if they have
# a test function of their own: they find the brokers, the traffic and the server there.
#
#   recette/pass-collect.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker, openssl and Go, and the images already here (never pulled): the image of Kafka
# and prom/node-exporter:v1.8.2, and the jars of the agents, which are not in git (the
# jmx_exporter comes from Maven Central, Jolokia from the bench of KafkaBeat; see .gitignore):
# jmx_prometheus_javaagent-1.0.1.jar, jolokia-agent-1.7.2.jar (for Kafka 3.9) and
# jolokia-agent-2.6.3.jar (for 4.x), in
# bench/collect/agents or in the directory KC_AGENTS_DIR. Each image is a pass of about
# 12 minutes for the phases 1 to 3 (the agents are read once a minute: three readings, two for the secure ones), and the
# trials 1b and 1c add some 8 minutes (to be confirmed by the first pass); the
# images run one after the other; the bench is two JVMs of 384 MB, and the tests run at nice 15 (the
# workstation is limited by its CPU). The tests build their own copy of the binary of
# Koncierge in a temporary directory (TestMain), so neither bin/koncierge nor make build is
# needed. Environment: KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-collect:
# one log per image stays there). The lines "fact:" of the test, the findings of the run, are
# printed after each pass. The script holds the lock of its bench (/tmp/kc-banc-collect.lock, the
# same as pass-alertdelay.sh) and one place of two for a bench on the machine (/tmp/kc-banc-slot-1.lock
# or -2): do not wrap it in flock. Whatever happens, the bench is removed at the end (the containers
# kc-collect-*, their data, the network). Exit status 0 when every test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-collect}
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
tests='^(TestCollectOnARealKafka)$'
node_image=prom/node-exporter:v1.8.2
mkdir -p "$work"

for tool in docker openssl; do
	command -v "$tool" > /dev/null || {
		echo "$tool is required"
		exit 2
	}
done
agents=${KC_AGENTS_DIR:-bench/collect/agents}
for jar in jmx_prometheus_javaagent-1.0.1.jar jolokia-agent-1.7.2.jar jolokia-agent-2.6.3.jar; do
	[ -f "$agents/$jar" ] || {
		echo "the agent $jar is not in $agents (KC_AGENTS_DIR): it is not in git"
		exit 2
	}
done

# The lock of the bench before anything is removed: the cleanup below then removes nobody else's containers.
exec 9> /tmp/kc-banc-collect.lock
if ! flock -n 9; then echo "waiting for the bench collect..."; flock 9; fi
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() {
	docker rm -fv kc-collect-b1 kc-collect-b2 kc-collect-node1 kc-collect-node2 > /dev/null 2>&1 || true
	docker network rm kc-collect-net > /dev/null 2>&1 || true
}
trap bench_down EXIT

rows=()
fails=0
for image in "${images[@]}"; do
	missing=""
	for need in "$image" "$node_image"; do
		if ! docker image inspect "$need" > /dev/null 2>&1; then missing=$need; fi
	done
	if [ -n "$missing" ]; then
		echo "$missing is not here, and images are never pulled"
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
		-run "$tests" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^(--- |=== RUN|ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E '^ +collect[a-z_]*_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +collect[a-z_]*_test.go:[0-9]+: fact: /  - /' || true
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
