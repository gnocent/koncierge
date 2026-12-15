#!/usr/bin/env bash
# Starts the mini-bench of the ecosystem (Kafka, Schema Registry, Kafka Connect) and waits
# until each answers. Nothing is pulled: an image that is not here is named, and the
# script fails. KC_KAFKA_IMAGE chooses the image of Kafka and of Connect. KC_REGISTRY=karapace
# also starts Karapace (compose-v15.yaml) on http://127.0.0.1:28584, beside the registry of Confluent
# whose console tools the recipe keeps using.
set -euo pipefail
cd "$(dirname "$0")"
kafka=${KC_KAFKA_IMAGE:-apache/kafka:4.4.0}
registry=${KC_REGISTRY_IMAGE:-confluentinc/cp-schema-registry:7.9.1}
files=(-f compose.yaml)
images=("$kafka" "$registry")
if [ "${KC_REGISTRY:-}" = karapace ]; then
	files+=(-f compose-v15.yaml)
	images+=("${KC_KARAPACE_IMAGE:-ghcr.io/aiven-open/karapace:6.2.4}")
fi
for image in "${images[@]}"; do
	if ! docker image inspect "$image" > /dev/null 2>&1; then
		echo "up.sh: the image $image is not here, and images are never pulled" >&2
		exit 1
	fi
done
export KC_KAFKA_IMAGE=$kafka KC_REGISTRY_IMAGE=$registry
# A container that exits while the others start (the registry of Confluent did once, with Karapace
# beside it, and the cause was not found) is started again once: `up` restarts what stopped.
docker compose "${files[@]}" up -d --wait --pull never || {
	echo "up.sh: a container of the bench stopped, starting again" >&2
	docker ps -a --filter name=-eco --format '{{.Names}} {{.Status}}' >&2
	docker logs --tail 15 registry-eco >&2 || true
	docker compose "${files[@]}" up -d --wait --pull never
}
# The REST API of Connect answers before its plugins are known: wait for the FileStream ones.
for _ in $(seq 1 60); do
	if curl -sf http://127.0.0.1:28583/connector-plugins 2> /dev/null | grep -q FileStreamSink; then
		exit 0
	fi
	sleep 2
done
echo "up.sh: Kafka Connect does not list the FileStream connectors (plugin.path)" >&2
docker logs --tail 30 connect-eco >&2 || true
exit 1
