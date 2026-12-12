#!/usr/bin/env bash
# Criterion 8 of the v3, a night on a real Kafka, in WSL: previews, a job and its
# cost at a large size, 80,000 partitions by default. Same conditions as
# pass-kafka.sh, whose head says what WSL needs. The output is in
# KONCIERGE_PASS_DIR, /tmp/koncierge-pass by default: placement.out.
set -uo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
pass=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass}
mkdir -p "$pass"

[ "$(sysctl -n vm.max_map_count)" -ge 262144 ] || { echo "vm.max_map_count is too low: see the top of pass-kafka.sh"; exit 2; }
[ "$(free -g | awk '/^Mem:/ { print $2 }')" -ge 48 ] || { echo "WSL has too little memory: see the top of pass-kafka.sh"; exit 2; }

export KC_BROKER_HEAP=3g KC_BROKER_MEM=4g KC_BROKER_CPUS=1 KC_BROKER_THREADS=4
export KC_BROKER_JVM="-XX:+UseSerialGC -XX:+ExitOnOutOfMemoryError"
make banc-up
KONCIERGE_SCALE_PLACEMENT=1 KONCIERGE_SCALE_TOPICS=${KONCIERGE_SCALE_TOPICS:-20000} \
  go test -tags bench -count=1 -run TestRealPlacement -v -timeout 6h ./recette/ > "$pass/placement.out" 2>&1
echo "exit=$?" >> "$pass/placement.out"
docker stats --no-stream --format '{{.Name}} {{.CPUPerc}} {{.MemUsage}}' >> "$pass/placement.out"

# These resources are for this pass only: the next make banc-up starts light.
make banc-stop
docker compose -f banc-consoles/compose.yaml --profile consoles down -v

tail -n 1 "$pass/placement.out"
