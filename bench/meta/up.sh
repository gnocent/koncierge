#!/usr/bin/env bash
# Starts the bench of the metadata log (four brokers, three of them controllers) and waits until
# the four brokers are registered. Nothing is pulled: an image that is not here is named, and the script fails.
# KC_KAFKA_IMAGE chooses the image of Kafka. KC_META_COMPOSE_OVERRIDE names the compose files of a
# variant (compose.scram.yaml, compose.snapshots.yaml, compose.tls.yaml), merged over compose.yaml.
set -euo pipefail
cd "$(dirname "$0")"
kafka=${KC_KAFKA_IMAGE:-apache/kafka:4.4.0}
if ! docker image inspect "$kafka" > /dev/null 2>&1; then
	echo "up.sh: the image $kafka is not here, and images are never pulled" >&2
	exit 1
fi
export KC_KAFKA_IMAGE=$kafka
files=(-f compose.yaml)
for f in ${KC_META_COMPOSE_OVERRIDE:-}; do
	files+=(-f "$f")
	# The TLS variant needs its certificates (and KC_META_CLIENT_AUTH=required makes it an mTLS one).
	if [ "$f" = compose.tls.yaml ]; then bash ./certs.sh; fi
done
docker compose "${files[@]}" up -d --wait --pull never
# The brokers listen before the controllers answer: a topic with a replication factor of 4 can
# only be made when all four brokers are registered.
for _ in $(seq 1 60); do
	if docker exec kc-meta-n1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server kc-meta-n1:9092 \
		--create --if-not-exists --topic kc-meta-ready --partitions 1 --replication-factor 4 > /dev/null 2>&1; then
		docker exec kc-meta-n1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server kc-meta-n1:9092 \
			--delete --topic kc-meta-ready > /dev/null 2>&1 || true
		exit 0
	fi
	sleep 2
done
echo "up.sh: the four brokers are not all registered" >&2
docker logs --tail 20 kc-meta-n4 >&2 || true
exit 1
