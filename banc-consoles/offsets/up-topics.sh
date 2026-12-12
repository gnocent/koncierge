#!/usr/bin/env bash
# up.sh of the bench of the offsets with compose.topics.yaml on top (retention checked every 5 s): the
# four brokers, then the wait until all four are registered. Nothing is pulled. KC_KAFKA_IMAGE chooses the
# image. The bench goes down with `docker compose -f compose.yaml down -v`, as the other one.
set -euo pipefail
cd "$(dirname "$0")"
kafka=${KC_KAFKA_IMAGE:-apache/kafka:4.4.0}
if ! docker image inspect "$kafka" > /dev/null 2>&1; then
	echo "up-topics.sh: the image $kafka is not here, and images are never pulled" >&2
	exit 1
fi
export KC_KAFKA_IMAGE=$kafka
docker compose -f compose.yaml -f compose.topics.yaml up -d --wait --pull never
for _ in $(seq 1 60); do
	if docker exec kc-offsets-n1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server kc-offsets-n1:9092 \
		--create --if-not-exists --topic kc-offsets-ready --partitions 1 --replication-factor 4 > /dev/null 2>&1; then
		docker exec kc-offsets-n1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server kc-offsets-n1:9092 \
			--delete --topic kc-offsets-ready > /dev/null 2>&1 || true
		exit 0
	fi
	sleep 2
done
echo "up-topics.sh: the four brokers are not all registered" >&2
docker logs --tail 20 kc-offsets-n4 >&2 || true
exit 1
