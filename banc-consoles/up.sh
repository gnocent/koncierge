#!/usr/bin/env bash
# Démarre le banc, le peuple s'il est neuf, puis relance le trafic, détaché.
# Usage (WSL) : make banc-up ; arrêt : make banc-stop.
set -euo pipefail
cd "$(dirname "$0")/.."
docker compose -f banc-consoles/compose.yaml up -d --wait --build
if docker exec -e JMX_PORT= -e KAFKA_JMX_PORT= kafka-a-1 /opt/kafka/bin/kafka-topics.sh \
	--bootstrap-server kafka-a:9092 --list | grep -qx orders; then
	mode=reprise
else
	bash banc-consoles/seed.sh
	mode=
fi
# /tmp ne survit pas à un redémarrage, et un banc déjà peuplé ne repasse pas par seed.sh.
[ -x /tmp/kc-harness ] || (cd "${KAFKABEAT:?set KAFKABEAT to the kafkabeat checkout}" && go build -o /tmp/kc-harness ./bench/harness)
pkill -f "[k]c-harness" || true
# Un consommateur relancé trop tôt trouve son port de contrôle pris et s'arrête.
for _ in $(seq 1 100); do pgrep -f "[k]c-harness" > /dev/null || break; sleep 0.2; done
nohup setsid bash banc-consoles/traffic.sh $mode >/dev/null 2>&1 &
echo "banc prêt"
