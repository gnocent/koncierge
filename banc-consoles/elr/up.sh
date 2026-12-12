#!/usr/bin/env bash
# Starts the bench of the Kafka 4.x surfaces (one dedicated controller, three brokers, two Docker networks)
# and waits until the three brokers are registered. Nothing is pulled: an image that is not here is named,
# and the script fails. KC_KAFKA_IMAGE chooses the image of Kafka (apache/kafka:4.4.0 by default).
# Stop: docker compose -f banc-consoles/elr/compose.yaml down -v
set -euo pipefail
cd "$(dirname "$0")"
kafka=${KC_KAFKA_IMAGE:-apache/kafka:4.4.0}
if ! docker image inspect "$kafka" > /dev/null 2>&1; then
	echo "up.sh: the image $kafka is not here, and images are never pulled" >&2
	exit 1
fi
export KC_KAFKA_IMAGE=$kafka
docker compose -f compose.yaml up -d --wait --pull never
# The brokers listen before the controller has registered them all: a topic of three replicas can
# only be made when the three are registered.
for _ in $(seq 1 60); do
	if docker exec kc-elr-n1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 \
		--create --if-not-exists --topic kc-elr-ready --partitions 1 --replication-factor 3 > /dev/null 2>&1; then
		docker exec kc-elr-n1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 \
			--delete --topic kc-elr-ready > /dev/null 2>&1 || true
		exit 0
	fi
	sleep 2
done
echo "up.sh: the three brokers are not all registered" >&2
docker logs --tail 20 kc-elr-n3 >&2 || true
exit 1
