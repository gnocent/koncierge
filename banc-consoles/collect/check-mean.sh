#!/usr/bin/env bash
# A2b step 2: is the Mean of the TotalTimeMs histogram (Produce) cumulated since the start of the
# broker, like Count? If it is, the mean of an interval is
#     (Mean2*Count2 - Mean1*Count1) / (Count2 - Count1)
# and it must match what the client measures on the same interval, for two loads of very different
# latency, and after a restart (Count falls back: no mean for that interval).
#
# One apache/kafka broker (3.9.2, then 4.4.0) in KRaft combined mode with the Jolokia agent
# (1.7.2 / 2.6.3, like record.sh). One container at a time, named kc-collect-mean-*, on ports above
# 29500, removed at the end whatever happens. Nothing is pulled; no jmx_exporter.
#
# Independent measure: the request log of the broker itself (DEBUG, one line per request with its
# totalTimeMs, the quantity that the histogram counts), the Produce lines in order: lines
# (Count1, Count2] are the requests of the interval. The mean of those lines is what the formula
# must give. The client's view (request-latency-avg of the producer) is printed for information
# only: it also holds the time to send the request, so it is not the broker's TotalTimeMs.
#
# Usage: nice bash banc-consoles/collect/check-mean.sh      (output: lines 'fact:' and one 'PASS'/'FAIL')
# KC_AGENTS: folder of the jars (default ./agents, which is not versioned).
set -euo pipefail

cd "$(dirname "$0")/../.."
COLLECT=$PWD/banc-consoles/collect
AGENTS=${KC_AGENTS:-$COLLECT/agents}
TOLERANCE=10 # percent
MBEAN='kafka.network:type=RequestMetrics,name=TotalTimeMs,request=Produce'

CONTAINERS=()
TMP=$(mktemp -d)
cleanup() { set +e; for c in "${CONTAINERS[@]}"; do docker rm -f "$c" >/dev/null 2>&1; done; rm -rf "$TMP"; }
trap 'rc=$?; cleanup; exit $rc' EXIT
trap 'exit 130' INT TERM

for image in apache/kafka:3.9.2 apache/kafka:4.4.0; do
	docker image inspect "$image" >/dev/null 2>&1 || { echo "missing image $image (no pull here)" >&2; exit 1; }
done
for jar in jolokia-agent-1.7.2.jar jolokia-agent-2.6.3.jar; do
	[ -f "$AGENTS/$jar" ] || { echo "missing $AGENTS/$jar" >&2; exit 1; }
done

free_port() {
	local p=29501 listening
	listening=$(ss -ltn | awk '{print $4}')
	while grep -q ":$p\$" <<<"$listening"; do p=$((p + 1)); done
	echo "$p"
}

kafka() { # kafka NAME TOOL ARGS...: a tool of the image, without the agent
	local name=$1 tool=$2
	shift 2
	docker exec -e KAFKA_OPTS= -e KAFKA_LOG4J_OPTS= "$name" "/opt/kafka/bin/$tool" "$@"
}

wait_ready() {
	local name=$1 i
	for i in $(seq 1 90); do
		[ "$(docker inspect -f '{{.State.Running}}' "$name")" = true ] || { docker logs "$name" 2>&1 | tail -20 >&2; return 1; }
		kafka "$name" kafka-topics.sh --bootstrap-server localhost:9092 --list >/dev/null 2>&1 && return 0
		sleep 2
	done
	return 1
}

# read_produce PORT: prints "Mean Count" of the Produce TotalTimeMs, read through Jolokia.
read_produce() {
	curl -sS --max-time 20 --fail "http://127.0.0.1:$1/jolokia/read/$MBEAN/Mean,Count" |
		jq -r '"\(.value.Mean) \(.value.Count)"'
}

# produce_log NAME FROM TO [round]: the mean totalTimeMs of the Produce lines FROM+1..TO of the request
# log; with "round", of the values rounded to whole milliseconds (the histogram is fed with whole
# milliseconds: Math.round of totalTimeMs, so below one millisecond the Mean is biased upwards).
# 3.9.2 writes it to kafka-request.log (its log4j file, copied from the image and set to DEBUG),
# 4.4.0 writes it to the standard output (KAFKA_LOG4J_LOGGERS).
produce_log() {
	{ docker exec "$1" cat /opt/kafka/logs/kafka-request.log 2>/dev/null; docker logs "$1" 2>&1; } |
		grep '"requestApiKeyName":"PRODUCE"' | grep -o '"totalTimeMs":[0-9.]*' | cut -d: -f2 |
		awk -v from="$2" -v to="$3" -v r="${4:-}" 'NR > from && NR <= to { s += (r == "round" ? int($1 + 0.5) : $1); n++ } END { if (n != to - from) { print "short:" n; exit } printf "%.4f", s / n }'
}

# load NAME RECORDS SIZE THROUGHPUT: a producer, one record per request (linger 0, acks 1);
# prints the client's mean request latency in ms.
load() {
	local name=$1 n=$2 size=$3 tp=$4
	kafka "$name" kafka-producer-perf-test.sh --topic kc-mean --num-records "$n" --record-size "$size" --throughput "$tp" \
		--print-metrics --producer-props bootstrap.servers=localhost:9092 linger.ms=0 acks=1 max.request.size=4000000 2>&1 |
		awk '/producer-metrics:request-latency-avg:\{client-id=perf-producer-client\}/ { v = $NF } END { print v }' |
		tr -d ' '
}

# interval MEAN1 COUNT1 MEAN2 COUNT2: the mean of the interval, or "none" when Count did not grow.
interval() {
	awk -v m1="$1" -v c1="$2" -v m2="$3" -v c2="$4" 'BEGIN { if (c2 <= c1) print "none"; else printf "%.4f", (m2 * c2 - m1 * c1) / (c2 - c1) }'
}

gap() { awk -v a="$1" -v b="$2" 'BEGIN { d = a - b; if (d < 0) d = -d; printf "%.1f", 100 * d / b }'; }

verdict=PASS
check() { # check LABEL BROKER_MEAN CLIENT_MEAN
	local g
	g=$(gap "$2" "$3" 2>/dev/null) || { echo "fact: $version $1 request log unusable ($3)"; verdict=FAIL; return 0; }
	echo "fact: $version $1 formula=$2 ms request-log=$3 ms gap=${g}%"
	awk -v g="$g" -v t="$TOLERANCE" 'BEGIN { exit !(g < t) }' || verdict=FAIL
}

for spec in "3.9.2 jolokia-agent-1.7.2.jar" "4.4.0 jolokia-agent-2.6.3.jar"; do
	read -r version jolokia <<<"$spec"
	name=kc-collect-mean-${version//./}
	port=$(free_port)
	CONTAINERS+=("$name")
	log4j=()
	if [ "$version" = 3.9.2 ]; then # log4j 1: the request logger of the image's file, at DEBUG
		docker run --rm --entrypoint cat "apache/kafka:$version" /opt/kafka/config/log4j.properties |
			sed 's/^log4j.logger.kafka.network.RequestChannel\$=.*/log4j.logger.kafka.network.RequestChannel$=DEBUG, requestAppender/; s/^log4j.logger.kafka.request.logger=.*/log4j.logger.kafka.request.logger=DEBUG, requestAppender/' >"$TMP/log4j.properties"
		log4j=(-e KAFKA_LOG4J_OPTS=-Dlog4j.configuration=file:/opt/log4j/log4j.properties)
	fi
	docker run -d --name "$name" -p "127.0.0.1:$port:$port" \
		-e KAFKA_NODE_ID=1 -e KAFKA_PROCESS_ROLES=broker,controller \
		-e KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093 -e KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER \
		-e KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT \
		-e KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT \
		-e KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093 -e KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092 \
		-e KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1 -e KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1 \
		-e KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1 -e KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0 \
		-e KAFKA_AUTO_CREATE_TOPICS_ENABLE=false -e KAFKA_HEAP_OPTS="-Xms512m -Xmx512m" \
		-e KAFKA_MESSAGE_MAX_BYTES=4000000 -e KAFKA_REPLICA_FETCH_MAX_BYTES=4000000 \
		-e KAFKA_OPTS="-javaagent:/opt/agents/$jolokia=host=0.0.0.0,port=$port" \
		-e KAFKA_LOG4J_LOGGERS="kafka.request.logger=DEBUG" "${log4j[@]}" \
		-v "$AGENTS:/opt/agents:ro" -v "$TMP:/opt/log4j:ro" "apache/kafka:$version" >/dev/null
	wait_ready "$name"
	kafka "$name" kafka-topics.sh --bootstrap-server localhost:9092 --create --topic kc-mean --partitions 1 >/dev/null

	load "$name" 300 200 200 >/dev/null # warm-up of both JVMs, not measured
	read -r m0 c0 <<<"$(read_produce "$port")"

	# Load A: small records (1 KiB, 400 per second). Load B: 1 MiB records, 15 per second.
	cA=$(load "$name" 4000 1024 400)
	lA=; lB=
	read -r m1 c1 <<<"$(read_produce "$port")"
	cB=$(load "$name" 150 1000000 15)
	read -r m2 c2 <<<"$(read_produce "$port")"
	echo "fact: $version cumulated Mean/Count: start=$m0/$c0 afterA=$m1/$c1 afterB=$m2/$c2"
	iA=$(interval "$m0" "$c0" "$m1" "$c1")
	iB=$(interval "$m1" "$c1" "$m2" "$c2")
	lA=$(produce_log "$name" "$c0" "$c1" round)
	lB=$(produce_log "$name" "$c1" "$c2" round)
	rA=$(produce_log "$name" "$c0" "$c1")
	rB=$(produce_log "$name" "$c1" "$c2")
	echo "fact: $version raw (unrounded) request log: A=$rA ms (formula is $(gap "$iA" "$rA")% off, the rounding), B=$rB ms (formula is $(gap "$iB" "$rB")% off)"
	echo "fact: $version client view (request-latency-avg, includes sending): A=$cA ms, B=$cB ms"
	check "load A (1 KiB), log rounded to whole ms" "$iA" "$lA"
	check "load B (1 MiB), log rounded to whole ms" "$iB" "$lB"
	awk -v g="$(gap "$iB" "$rB")" -v t="$TOLERANCE" 'BEGIN { exit !(g < t) }' || { echo "fact: $version load B off by more than ${TOLERANCE}% from the raw log"; verdict=FAIL; }
	# The cumulated Mean alone would hide the difference between the loads: it must stay far from B's.
	echo "fact: $version cumulated Mean after B=$m2 ms vs interval B=$iB ms"

	# Restart (same container, the log directory stays): Count falls back to a small number.
	docker restart "$name" >/dev/null
	wait_ready "$name"
	read -r m3 c3 <<<"$(read_produce "$port" || echo "- -")"
	echo "fact: $version after restart Mean/Count: $m3/$c3 (before: $m2/$c2); interval=$(interval "$m2" "$c2" "${m3:-0}" "${c3:-0}")"
	if awk -v c3="${c3:-0}" -v c2="$c2" 'BEGIN { exit !(c3 < c2) }'; then
		echo "fact: $version Count falls back after a restart: the reset is detectable"
	else
		echo "fact: $version Count did NOT fall back after a restart"
		verdict=FAIL
	fi
	docker rm -f "$name" >/dev/null
done

echo "$verdict (tolerance ${TOLERANCE}%)"
[ "$verdict" = PASS ]
