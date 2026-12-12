#!/usr/bin/env bash
# Criterion 8, a night on a real Kafka, in WSL: 25,000, 50,000 then 100,000
# partitions, with the screens in a browser at each size. A size that fails is
# kept in the output: the last one measured is the ceiling of this workstation.
#
# 12 brokers of 4 GiB need more memory than WSL gives by default, and 25,000
# replicas per broker hold about 50,000 memory maps. Before it, in PowerShell:
#
#	Set-Content "$env:USERPROFILE\.wslconfig" "[wsl2]`nmemory=52GB`nkernelCommandLine=sysctl.vm.max_map_count=262144"
#	wsl --shutdown
#
# And after it:
#
#	Remove-Item "$env:USERPROFILE\.wslconfig"
#	wsl --shutdown
#
# The output is in KONCIERGE_PASS_DIR, /tmp/koncierge-pass by default: kafka.out.
set -uo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
pass=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass}
mkdir -p "$pass"

[ "$(sysctl -n vm.max_map_count)" -ge 262144 ] || { echo "vm.max_map_count is too low: see the top of this file"; exit 2; }
[ "$(free -g | awk '/^Mem:/ { print $2 }')" -ge 48 ] || { echo "WSL has too little memory: see the top of this file"; exit 2; }
# The hard limit: the JVM raises its own to it.
files=$(docker run --rm alpine:3.21 sh -c 'ulimit -Hn')
[ "$files" -ge 200000 ] || { echo "a container may open $files files only"; exit 2; }

export KC_BROKER_HEAP=3g KC_BROKER_MEM=4g KC_BROKER_CPUS=1 KC_BROKER_THREADS=4
export KC_BROKER_JVM="-XX:+UseSerialGC -XX:+ExitOnOutOfMemoryError"
make web
make banc-up
KONCIERGE_SCALE=1 KONCIERGE_SCALE_SCREENS=1 KONCIERGE_SCALE_TOPICS=${KONCIERGE_SCALE_TOPICS:-6250,12500,25000} \
  go test -tags bench -count=1 -run TestRealScale -v -timeout 11h ./recette/ > "$pass/kafka.out" 2>&1
echo "exit=$?" >> "$pass/kafka.out"
docker stats --no-stream --format '{{.Name}} {{.CPUPerc}} {{.MemUsage}}' >> "$pass/kafka.out"

# These resources are for this pass only: the next make banc-up starts light.
make banc-stop
docker compose -f banc-consoles/compose.yaml --profile consoles down -v

tail -n 1 "$pass/kafka.out"
