#!/usr/bin/env bash
# Records what a real Kafka writes in __consumer_offsets, for the tests of
# internal/offsetstream: one broker (KRaft, combined) at a time, a few consumer
# groups that commit one record at a time, join, leave and are replaced, then
# the raw records of the topic (key, value, timestamp) in
# internal/offsetstream/testdata/kafka-<version>.jsonl, and what the scenario did
# in kafka-<version>.expected.json.
#
# Usage (WSL): nice -n 15 bash banc-consoles/collect/record-offsets.sh [version...]
# Default: 3.9.2 then 4.4.0 (the images apache/kafka:<version> must be local:
# nothing is pulled). One container at a time, named kc-offsets-<version>, on
# 127.0.0.1:29650 (KC_OFFSETS_PORT to change it), removed at the end whatever happens.
set -euo pipefail
cd "$(dirname "$0")/../.."

PORT=${KC_OFFSETS_PORT:-29650}
OUT=internal/offsetstream/testdata
GO=$(command -v go || echo /usr/local/go/bin/go)
RECORD=$(mktemp -u /tmp/kc-offsets-record.XXXXXX)
NAME=""

cleanup() {
	if [ -n "$NAME" ]; then docker rm -f "$NAME" >/dev/null 2>&1 || true; fi
	rm -f "$RECORD"
}
trap cleanup EXIT

# a leftover of an earlier run is ours (the name says so): remove it first
for old in $(docker ps -aq --filter "name=^kc-offsets-"); do docker rm -f "$old" >/dev/null; done

"$GO" build -o "$RECORD" ./internal/offsetstream/testdata/record

[ $# -gt 0 ] || set -- 3.9.2 4.4.0
for version in "$@"; do
	NAME="kc-offsets-${version//./-}"
	echo "== Kafka $version ($NAME)"
	docker run -d --pull never --name "$NAME" --cpus 1 --memory 1g -p "127.0.0.1:$PORT:$PORT" \
		-e KAFKA_NODE_ID=1 -e KAFKA_PROCESS_ROLES=broker,controller \
		-e "KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093,EXTERNAL://:$PORT" \
		-e "KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092,EXTERNAL://127.0.0.1:$PORT" \
		-e KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT,EXTERNAL:PLAINTEXT \
		-e KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER -e KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT \
		-e KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093 \
		-e KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1 -e KAFKA_OFFSETS_TOPIC_NUM_PARTITIONS=5 \
		-e KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1 -e KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1 \
		-e KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0 -e KAFKA_AUTO_CREATE_TOPICS_ENABLE=true \
		-e KAFKA_HEAP_OPTS="-Xms256m -Xmx512m" \
		"apache/kafka:$version" >/dev/null

	for _ in $(seq 1 90); do
		docker exec "$NAME" /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --list >/dev/null 2>&1 && break
		sleep 1
	done
	docker exec "$NAME" /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --list >/dev/null

	# the consumer protocol of KIP-848 is enabled by default from Kafka 4.0 on only
	extra=()
	case "$version" in 4.*) extra=(-kip848) ;; esac
	"$RECORD" -bootstrap "127.0.0.1:$PORT" -out "$OUT/kafka-$version.jsonl" -expected "$OUT/kafka-$version.expected.json" "${extra[@]}"

	docker rm -f "$NAME" >/dev/null
	NAME=""
done
echo "recorded in $OUT"
