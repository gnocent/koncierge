#!/usr/bin/env bash
# Records what Kafka 4.4.0 writes in __consumer_offsets for the four kinds of group it knows:
# classic, consumer (KIP-848), share and streams (KIP-1071), to
# internal/offsetstream/testdata/groups-4.4.0.jsonl (same lines as record-offsets.sh), for the test
# that reads them with no record of an unknown key.
#
# One broker (KRaft, combined) whose share coordinator keeps one replica (the bench has one broker).
# The streams group is WordCountDemo of the image, with group.protocol=streams in a file of
# properties; it runs in the glibc JVM of the registry image (the RocksDB of the Alpine image of
# Kafka does not load: see recette/eco_v14_lot2_test.go).
#
# Usage: nice -n 15 bash banc-consoles/collect/record-groups4.sh
# Takes /tmp/kc-banc-versions.lock and one of the two places /tmp/kc-banc-slot-{1,2}.lock;
# the container kc-groups4 is removed at the end whatever happens.
set -euo pipefail
cd "$(dirname "$0")/../.."

exec 9>/tmp/kc-banc-versions.lock
flock 9
if exec 8>/tmp/kc-banc-slot-1.lock && flock -n 8; then :; elif exec 8>/tmp/kc-banc-slot-2.lock && flock -n 8; then :; else
	exec 8>/tmp/kc-banc-slot-1.lock
	flock 8
fi

IMAGE=${KC_KAFKA_IMAGE:-apache/kafka:4.4.0}
REGISTRY_IMAGE=${KC_REGISTRY_IMAGE:-confluentinc/cp-schema-registry:7.9.1}
PORT=${KC_GROUPS4_PORT:-29660}
NAME=kc-groups4
DEMO=kc-groups4-demo
OUT=internal/offsetstream/testdata
GO=$(command -v go || echo /usr/local/go/bin/go)
WORK=$(mktemp -d /tmp/kc-groups4.XXXXXX)
KT="docker exec $NAME /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092"

cleanup() {
	docker rm -f "$DEMO" "$NAME" >/dev/null 2>&1 || true
	rm -rf "$WORK"
}
trap cleanup EXIT
docker rm -f "$DEMO" "$NAME" >/dev/null 2>&1 || true

"$GO" build -o "$WORK/record" ./internal/offsetstream/testdata/record

docker run -d --pull never --name "$NAME" --cpus 1 --memory 1500m -p "127.0.0.1:$PORT:$PORT" \
	-e KAFKA_NODE_ID=1 -e KAFKA_PROCESS_ROLES=broker,controller \
	-e "KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093,EXTERNAL://:$PORT" \
	-e "KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092,EXTERNAL://127.0.0.1:$PORT" \
	-e KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT,EXTERNAL:PLAINTEXT \
	-e KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER -e KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT \
	-e KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093 \
	-e KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1 -e KAFKA_OFFSETS_TOPIC_NUM_PARTITIONS=5 \
	-e KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1 -e KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1 \
	-e KAFKA_SHARE_COORDINATOR_STATE_TOPIC_REPLICATION_FACTOR=1 -e KAFKA_SHARE_COORDINATOR_STATE_TOPIC_MIN_ISR=1 \
	-e KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0 -e KAFKA_AUTO_CREATE_TOPICS_ENABLE=true \
	-e KAFKA_HEAP_OPTS="-Xms256m -Xmx768m" \
	"$IMAGE" >/dev/null

for _ in $(seq 1 90); do $KT --list >/dev/null 2>&1 && break; sleep 1; done
$KT --list >/dev/null

# the share group: a console share consumer reads a topic that is being written
$KT --create --topic kc-share-t --partitions 2 --replication-factor 1 >/dev/null
seq 1 30 | sed 's/^/share-message-/' | docker exec -i "$NAME" /opt/kafka/bin/kafka-console-producer.sh --bootstrap-server localhost:9092 --topic kc-share-t >/dev/null
docker exec "$NAME" timeout 40 /opt/kafka/bin/kafka-console-share-consumer.sh --bootstrap-server localhost:9092 --topic kc-share-t --group kc-share-g --timeout-ms 20000 >"$WORK/share.out" 2>&1 || true
echo "share consumer read $(grep -c share-message "$WORK/share.out" || true) messages"

# the streams group
$KT --create --topic streams-plaintext-input --partitions 2 --replication-factor 1 >/dev/null
$KT --create --topic streams-wordcount-output --partitions 2 --replication-factor 1 >/dev/null
printf 'all streams lead to kafka\nhello kafka streams\njoin kafka summit\n' | docker exec -i "$NAME" /opt/kafka/bin/kafka-console-producer.sh --bootstrap-server localhost:9092 --topic streams-plaintext-input >/dev/null
docker cp "$NAME:/opt/kafka/libs" "$WORK/libs"
printf 'group.protocol=streams\n' >"$WORK/streams.properties"
docker run -d --pull never --name "$DEMO" --network "container:$NAME" -v "$WORK/libs:/libs:ro" -v "$WORK/streams.properties:/streams.properties:ro" \
	--entrypoint java "$REGISTRY_IMAGE" -Xms64m -Xmx256m -cp "/libs/*" \
	org.apache.kafka.streams.examples.wordcount.WordCountDemo /streams.properties >/dev/null
for _ in $(seq 1 90); do
	docker exec "$NAME" /opt/kafka/bin/kafka-streams-application-reset.sh --help >/dev/null 2>&1 || true
	n=$(docker exec "$NAME" /opt/kafka/bin/kafka-console-consumer.sh --bootstrap-server localhost:9092 --topic streams-wordcount-output --from-beginning --timeout-ms 5000 2>/dev/null | wc -l || true)
	[ "${n:-0}" -ge 3 ] && break
	docker ps -q --filter "name=^$DEMO\$" | grep -q . || { docker logs "$DEMO" 2>&1 | tail -30; echo "WordCountDemo ended"; exit 1; }
done
echo "streams demo wrote $n counts"
sleep 35 # the commit interval of Streams is 30 s: the offsets of the input are committed
docker logs "$DEMO" 2>&1 | grep -i "protocol\|streams group\|StreamsGroup" | head -5 || true

# classic, static, deleted and consumer groups (KIP-848) of the usual scenario, then the dump of the whole topic
"$WORK/record" -bootstrap "127.0.0.1:$PORT" -out "$OUT/groups-4.4.0.jsonl" -expected "$WORK/expected.json" -kip848
docker stop -t 30 "$DEMO" >/dev/null || true
echo "recorded in $OUT/groups-4.4.0.jsonl"
