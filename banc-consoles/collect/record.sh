#!/usr/bin/env bash
# Records the REAL answers of the metric agents, for the tests of
# internal/brokermetrics and internal/hostmetrics:
#
#  - one apache/kafka broker in KRaft combined mode (3.9.2, then 4.4.0), with
#      * the Jolokia agent (1.7.2 on 3.9.2, 2.6.3 on 4.4.0, like the bench of KafkaBeat)
#      * the jmx_exporter with OUR rules (jmx-exporter-kafka.yml)
#    then, in two more runs, the jmx_exporter with the REAL Kafka examples of the
#    jmx_exporter project, unchanged (upstream/kafka-2_0_0.yml, then
#    upstream/kafka-kraft-3_0_0.yml). Two jmx_exporters cannot share a JVM.
#    Each run produces a little traffic and records two answers per agent, ten
#    seconds apart, so that the tests can compute real rates.
#  - the node_exporter, for about forty seconds, with some CPU and disk load in between.
#
# Usage (WSL, from anywhere):  nice -n 15 bash banc-consoles/collect/record.sh [all|brokers|hosts]
# Needs the images apache/kafka:3.9.2, apache/kafka:4.4.0 and
# prom/node-exporter:v1.8.2 (never pulled here), the jars in ./agents, and Go (to
# print the Jolokia request). One container at a time, named kc-collect-*, on ports
# above 29500, all removed at the end, whatever happens.
set -euo pipefail

cd "$(dirname "$0")/../.."
ROOT=$PWD
COLLECT=$ROOT/banc-consoles/collect
AGENTS=$COLLECT/agents
BROKERS_OUT=$ROOT/internal/brokermetrics/testdata
HOSTS_OUT=$ROOT/internal/hostmetrics/testdata
JMX_JAR=jmx_prometheus_javaagent-1.0.1.jar
NODE_IMAGE=prom/node-exporter:v1.8.2
# The traffic: 2,000 messages of 200 bytes per second for 50 seconds.
RECORDS=100000

TMP=$(mktemp -d)
CONTAINERS=()
BG_PIDS=()
cleanup() {
	set +e
	for pid in "${BG_PIDS[@]}"; do kill "$pid" 2>/dev/null; done
	for c in "${CONTAINERS[@]}"; do docker rm -f "$c" >/dev/null 2>&1; done
	rm -rf "$TMP" /tmp/kc-collect-dd
}
trap 'rc=$?; cleanup; exit $rc' EXIT
trap 'exit 130' INT TERM

GO=$(command -v go || echo /usr/local/go/bin/go)
mkdir -p "$BROKERS_OUT" "$HOSTS_OUT"

for image in apache/kafka:3.9.2 apache/kafka:4.4.0 "$NODE_IMAGE"; do
	docker image inspect "$image" >/dev/null 2>&1 || { echo "missing image $image (no pull here)" >&2; exit 1; }
done
for jar in "$JMX_JAR" jolokia-agent-1.7.2.jar jolokia-agent-2.6.3.jar; do
	[ -f "$AGENTS/$jar" ] || { echo "missing $AGENTS/$jar" >&2; exit 1; }
done

# free_port prints the first port above 29500 that nobody listens to and that is
# not one of the arguments.
free_port() {
	local p=29501 listening
	listening=$(ss -ltn | awk '{print $4}')
	while grep -q ":$p\$" <<<"$listening" || [[ " $* " == *" $p "* ]]; do p=$((p + 1)); done
	echo "$p"
}

# The body that the Jolokia reader posts (one bulk request).
KC_JOLOKIA_REQUEST_OUT=$TMP/jolokia-request.json "$GO" test -count=1 -run '^TestWriteJolokiaRequest$' ./internal/brokermetrics/ >/dev/null
[ -s "$TMP/jolokia-request.json" ] || { echo "the Jolokia request was not written" >&2; exit 1; }

kafka() { # kafka NAME TOOL ARGS...: a tool of the broker's image, without the agents
	local name=$1 tool=$2
	shift 2
	docker exec -e KAFKA_OPTS= "$name" "/opt/kafka/bin/$tool" "$@"
}

start_broker() { # start_broker NAME VERSION KAFKA_OPTS PORT...
	local name=$1 version=$2 opts=$3
	shift 3
	local publish=()
	for p in "$@"; do publish+=(-p "127.0.0.1:$p:$p"); done
	CONTAINERS+=("$name")
	docker run -d --name "$name" "${publish[@]}" \
		-e KAFKA_NODE_ID=1 -e KAFKA_PROCESS_ROLES=broker,controller \
		-e KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093 -e KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER \
		-e KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT \
		-e KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT \
		-e KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093 -e KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092 \
		-e KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1 -e KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1 \
		-e KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1 -e KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0 \
		-e KAFKA_AUTO_CREATE_TOPICS_ENABLE=false -e KAFKA_HEAP_OPTS="-Xms512m -Xmx512m" \
		-e KAFKA_OPTS="$opts" \
		-v "$AGENTS:/opt/agents:ro" -v "$COLLECT:/opt/conf:ro" \
		"apache/kafka:$version" >/dev/null
	# The agents are in KAFKA_OPTS, so the tools of the image need it emptied (kafka()).
	local i
	for i in $(seq 1 90); do
		if [ "$(docker inspect -f '{{.State.Running}}' "$name")" != true ]; then
			docker logs "$name" 2>&1 | tail -30 >&2
			echo "$name stopped" >&2
			return 1
		fi
		if kafka "$name" kafka-topics.sh --bootstrap-server localhost:9092 --list >/dev/null 2>&1; then
			return 0
		fi
		sleep 2
	done
	docker logs "$name" 2>&1 | tail -30 >&2
	echo "$name did not become ready" >&2
	return 1
}

# traffic NAME: a topic, a producer and a consumer in the background.
traffic() {
	local name=$1
	kafka "$name" kafka-topics.sh --bootstrap-server localhost:9092 --create --topic kc-record --partitions 3 >/dev/null
	kafka "$name" kafka-producer-perf-test.sh --topic kc-record --num-records "$RECORDS" --record-size 200 --throughput 2000 \
		--producer-props bootstrap.servers=localhost:9092 >"$TMP/producer.log" 2>&1 &
	BG_PIDS+=($!)
	PRODUCER=$!
	kafka "$name" kafka-console-consumer.sh --bootstrap-server localhost:9092 --topic kc-record --group kc-record \
		--from-beginning --max-messages "$RECORDS" --timeout-ms 60000 >/dev/null 2>&1 &
	BG_PIDS+=($!)
	CONSUMER=$!
}

# wait_traffic PORT: waits until the exporter shows the producer and the consumer at work.
wait_traffic() {
	local i out
	for i in $(seq 1 45); do
		out=$(curl -sf --max-time 10 "http://127.0.0.1:$1/metrics" | awk '
			$1 ~ /^(koncierge_broker_messages_in_total|kafka_server_brokertopicmetrics_messagesin_total)$/ { m = $2 }
			$1 ~ /^(koncierge_broker_bytes_out_total|kafka_server_brokertopicmetrics_bytesout_total)$/ { o = $2 }
			END { print (m + 0 >= 5000 && o + 0 > 0) ? "ready" : "wait" }') || out=wait
		[ "$out" = ready ] && return 0
		sleep 2
	done
	echo "no traffic seen on port $1" >&2
	return 1
}

get() { # get URL OUTPUT [curl args...]
	local url=$1 out=$2
	shift 2
	curl -sS --max-time 20 --fail "$@" -o "$out" "$url"
}

# record_run LABEL VERSION KAFKA_OPTS PORT AGENT_KIND...
#   jolokia+ours:  Jolokia on JPORT, the jmx_exporter with our rules on EPORT
#   upstream-*:    the jmx_exporter with a rules file of the project's examples on EPORT
record_run() {
	local label=$1 version=$2 opts=$3 jport=$4 eport=$5 name=kc-collect-$1-$2
	name=${name//./}
	echo "== $label on Kafka $version" >&2
	local ports=("$eport")
	[ -n "$jport" ] && ports+=("$jport")
	start_broker "$name" "$version" "$opts" "${ports[@]}"
	traffic "$name"
	wait_traffic "$eport"
	local snap
	for snap in a b; do
		# The page of the generic rules is large: one snapshot of it is enough.
		[ "$snap" = b ] && [[ $EXPORTER == prom-upstream-* ]] && break
		if [ -n "$jport" ]; then
			get "http://127.0.0.1:$jport/jolokia/?canonicalNaming=true" "$BROKERS_OUT/$label-jolokia-$snap.json" \
				-H 'Content-Type: application/json' --data-binary @"$TMP/jolokia-request.json"
		fi
		get "http://127.0.0.1:$eport/metrics" "$BROKERS_OUT/$label-$EXPORTER-$snap.txt" -H 'Accept: text/plain;version=0.0.4'
		[ "$snap" = a ] && sleep 10
	done
	wait "$PRODUCER" "$CONSUMER" || true
	tail -1 "$TMP/producer.log" >&2
	docker rm -f "$name" >/dev/null
}

WHAT=${1:-all}
[[ $WHAT == all || $WHAT == brokers || $WHAT == hosts ]] || { echo "usage: record.sh [all|brokers|hosts]" >&2; exit 2; }

for spec in "kafka39 3.9.2 jolokia-agent-1.7.2.jar" "kafka44 4.4.0 jolokia-agent-2.6.3.jar"; do
	[[ $WHAT == all || $WHAT == brokers ]] || break
	read -r label version jolokia <<<"$spec"
	jport=$(free_port)
	eport=$(free_port "$jport")
	EXPORTER=prom-ours
	record_run "$label" "$version" \
		"-javaagent:/opt/agents/$jolokia=host=0.0.0.0,port=$jport -javaagent:/opt/agents/$JMX_JAR=0.0.0.0:$eport:/opt/conf/jmx-exporter-kafka.yml" \
		"$jport" "$eport"
	for example in classic:kafka-2_0_0 kraft:kafka-kraft-3_0_0; do
		EXPORTER=prom-upstream-${example%%:*}
		record_run "$label" "$version" \
			"-javaagent:/opt/agents/$JMX_JAR=0.0.0.0:$eport:/opt/conf/upstream/${example#*:}.yml" \
			"" "$eport"
	done
done

if [[ $WHAT == all || $WHAT == hosts ]]; then
# The node_exporter on the host (as it runs in production: the machine's network
# and the machine's file systems, read through /host).
echo "== node_exporter" >&2
nport=$(free_port)
CONTAINERS+=(kc-collect-node)
docker run -d --name kc-collect-node --net=host --pid=host -v /:/host:ro "$NODE_IMAGE" \
	--path.rootfs=/host --web.listen-address="127.0.0.1:$nport" >/dev/null
for _ in $(seq 1 30); do
	curl -sf --max-time 5 -o /dev/null "http://127.0.0.1:$nport/metrics" && break
	sleep 1
done
sleep 4
scrub() { sed -E 's/nodename="[^"]*"/nodename="recorded-host"/' "$1" >"$2"; }
get "http://127.0.0.1:$nport/metrics" "$TMP/node-a.txt"
# Some load between the two answers: two busy loops, a disk write, some traffic on the loopback.
for _ in 1 2; do
	nice -n 19 timeout 25 sh -c 'while :; do :; done' &
	BG_PIDS+=($!)
done
dd if=/dev/zero of=/tmp/kc-collect-dd bs=1M count=300 conv=fsync status=none
for _ in $(seq 1 200); do curl -s -o /dev/null "http://127.0.0.1:$nport/metrics"; done
sleep 18
get "http://127.0.0.1:$nport/metrics" "$TMP/node-b.txt"
scrub "$TMP/node-a.txt" "$HOSTS_OUT/node-exporter-a.txt"
scrub "$TMP/node-b.txt" "$HOSTS_OUT/node-exporter-b.txt"
docker rm -f kc-collect-node >/dev/null

fi

ls -l "$BROKERS_OUT" "$HOSTS_OUT" >&2
echo "recorded" >&2
