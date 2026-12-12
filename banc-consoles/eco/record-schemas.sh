#!/usr/bin/env bash
# Records what a real Schema Registry writes in its topic (_schemas), for the tests of internal/schemalog:
# one Kafka broker and one registry at a time (Confluent 7.9.1, then Karapace 6.2.4), a scenario of requests (three
# versions of a subject, a soft and a permanent deletion of a version, the level of a subject and the global level,
# the mode, a subject deleted softly then for good, a subject with a context), then the raw records of the topic and
# the answers of the REST API, in internal/schemalog/testdata/. Then the rights that reading a topic without a group
# takes, tried against a broker with ACLs (Kafka 3.9.2 and 4.4.0).
#
# Usage: nice -n 15 bash banc-consoles/eco/record-schemas.sh
# No image is pulled. The containers are named kc-schemalog-*, on a network of their own and on
# 127.0.0.1:29660 (Kafka) and 29661 (registry); they are removed at the end whatever happens. The bench of the
# ecosystem (compose.yaml) is not touched. The "note" of scenario.json is written by hand and kept.
set -euo pipefail
cd "$(dirname "$0")/../.."

KPORT=${KC_SCHEMALOG_KAFKA_PORT:-29660}
RPORT=${KC_SCHEMALOG_REGISTRY_PORT:-29661}
KAFKA=${KC_KAFKA_IMAGE:-apache/kafka:4.4.0}
OUT=internal/schemalog/testdata
GO=$(command -v go || echo /usr/local/go/bin/go)
TMP=$(mktemp -d /tmp/kc-schemalog.XXXXXX)
NET=kc-schemalog-net

cleanup() {
	for c in $(docker ps -aq --filter "name=^kc-schemalog-"); do docker rm -f "$c" >/dev/null 2>&1 || true; done
	docker network rm "$NET" >/dev/null 2>&1 || true
	rm -rf "$TMP"
}
trap cleanup EXIT
cleanup
docker network create "$NET" >/dev/null
"$GO" build -o "$TMP/record" ./internal/schemalog/testdata/record

kafka() { # image, extra env-file lines on stdin
	cat >"$TMP/kafka.env" <<ENV
KAFKA_NODE_ID=1
KAFKA_PROCESS_ROLES=broker,controller
KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER
KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093
KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1
KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR=1
KAFKA_TRANSACTION_STATE_LOG_MIN_ISR=1
KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS=0
KAFKA_HEAP_OPTS=-Xms256m -Xmx512m
ENV
	cat >>"$TMP/kafka.env"
	docker run -d --pull never --name kc-schemalog-kafka --network "$NET" --network-alias kc-schemalog-kafka \
		--cpus 1 --memory 1g -p "127.0.0.1:$KPORT:$KPORT" --env-file "$TMP/kafka.env" "$1" >/dev/null
}

wait_tcp() {
	for _ in $(seq 1 120); do
		(exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null && return 0
		sleep 1
	done
	echo "nothing on port $1" >&2
	return 1
}

plain_kafka() {
	kafka "$KAFKA" <<ENV
KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093,EXTERNAL://:$KPORT
KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://kc-schemalog-kafka:9092,EXTERNAL://127.0.0.1:$KPORT
KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT,EXTERNAL:PLAINTEXT
KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT
KAFKA_AUTO_CREATE_TOPICS_ENABLE=true
ENV
	wait_tcp "$KPORT"
	sleep 8
}

mkdir -p "$OUT"
echo '[]' >"$TMP/rights-all.json"

record() { # name, image, extra docker env
	local name=$1 image=$2
	shift 2
	echo "== $name"
	plain_kafka
	docker run -d --pull never --name kc-schemalog-registry --network "$NET" --cpus 1 --memory 768m \
		-p "127.0.0.1:$RPORT:8081" "$@" "$image" $REGISTRY_CMD >/dev/null
	"$TMP/record" -registry "http://127.0.0.1:$RPORT" -bootstrap "127.0.0.1:$KPORT" -topic _schemas \
		-out "$OUT/$name.jsonl" -calls "$TMP/$name.calls.json"
	docker rm -f kc-schemalog-registry kc-schemalog-kafka >/dev/null
}

if [ "${KC_SCHEMALOG_ONLY:-all}" != rights ]; then
REGISTRY_CMD=""
record confluent-7.9.1 confluentinc/cp-schema-registry:7.9.1 \
	-e SCHEMA_REGISTRY_HOST_NAME=kc-schemalog-registry -e SCHEMA_REGISTRY_LISTENERS=http://0.0.0.0:8081 \
	-e SCHEMA_REGISTRY_KAFKASTORE_BOOTSTRAP_SERVERS=kc-schemalog-kafka:9092 \
	-e SCHEMA_REGISTRY_KAFKASTORE_TOPIC_REPLICATION_FACTOR=1 -e SCHEMA_REGISTRY_HEAP_OPTS="-Xms128m -Xmx256m"
REGISTRY_CMD="python3 -m karapace"
record karapace-6.2.4 ghcr.io/aiven-open/karapace:6.2.4 \
	-e KARAPACE_ADVERTISED_HOSTNAME=kc-schemalog-registry -e KARAPACE_ADVERTISED_PORT=8081 \
	-e KARAPACE_BOOTSTRAP_URI=kc-schemalog-kafka:9092 -e KARAPACE_HOST=0.0.0.0 -e KARAPACE_PORT=8081 \
	-e KARAPACE_CLIENT_ID=kc-schemalog -e KARAPACE_GROUP_ID=kc-schemalog -e KARAPACE_MASTER_ELIGIBILITY=true \
	-e KARAPACE_TOPIC_NAME=_schemas -e KARAPACE_REPLICATION_FACTOR=1 -e KARAPACE_COMPATIBILITY=BACKWARD

fi

# the rights: a broker with ACLs, SASL PLAIN on the listener of the host (the one of the network stays plain: the image
# of Kafka wants a JAAS file for any advertised listener named SASL_*), a user "probe" that has none, then Describe, then Describe and Read
for version in 3.9.2 4.4.0; do
	echo "== rights on Kafka $version"
	JAAS='org.apache.kafka.common.security.plain.PlainLoginModule required username="admin" password="admin" user_admin="admin" user_probe="probe";'
	kafka "apache/kafka:$version" <<ENV
KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093,EXTERNAL://:$KPORT
KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://kc-schemalog-kafka:9092,EXTERNAL://127.0.0.1:$KPORT
KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT,EXTERNAL:SASL_PLAINTEXT
KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT
KAFKA_SASL_ENABLED_MECHANISMS=PLAIN
KAFKA_LISTENER_NAME_EXTERNAL_PLAIN_SASL_JAAS_CONFIG=$JAAS
KAFKA_AUTHORIZER_CLASS_NAME=org.apache.kafka.metadata.authorizer.StandardAuthorizer
KAFKA_SUPER_USERS=User:admin;User:ANONYMOUS
KAFKA_ALLOW_EVERYONE_IF_NO_ACL_FOUND=false
KAFKA_AUTO_CREATE_TOPICS_ENABLE=false
ENV
	wait_tcp "$KPORT"
	sleep 8
	"$TMP/record" -rights -bootstrap "127.0.0.1:$KPORT" -topic _schemas -rights-out "$TMP/rights-$version.json"
	jq --arg v "$version" '{($v): .}' "$TMP/rights-$version.json" >"$TMP/rights-$version.obj"
	docker rm -f kc-schemalog-kafka >/dev/null
done

if [ "${KC_SCHEMALOG_ONLY:-all}" = rights ]; then
	cat "$TMP"/rights-*.json
	exit 0
fi
note=$(jq -r '.note // empty' "$OUT/scenario.json" 2>/dev/null || true)
jq -n --arg note "$note" \
	--slurpfile c "$TMP/confluent-7.9.1.calls.json" --slurpfile k "$TMP/karapace-6.2.4.calls.json" \
	--slurpfile r1 "$TMP/rights-3.9.2.json" --slurpfile r2 "$TMP/rights-4.4.0.json" \
	'{note: $note, "confluent-7.9.1": $c[0], "karapace-6.2.4": $k[0], rights: {"kafka-3.9.2": $r1[0], "kafka-4.4.0": $r2[0]}}' >"$OUT/scenario.json"
echo "recorded in $OUT"
