#!/usr/bin/env bash
# Criterion 8 of the v9, the heavy pass on a real Kafka, in WSL: the bench of 12 brokers brought to
# 100,000 partitions tier by tier, what the collection costs there (TestRealHeavy: the cycles, the
# stream of every commit, a mute broker), then the placement at 80,000 partitions
# (TestRealPlacement). The end marks have no Kafka to wait for: TestMarksWriteCost, run first.
#
# The pass takes both places of the machine (/tmp/kc-banc-slot-1.lock then -2, waiting for each) so that no other
# pass runs while it does: do not wrap it in flock.
#
# The bench is stopped and removed at the end, whatever happens. The output is in
# KONCIERGE_PASS_DIR, /tmp/koncierge-pass by default: marks.out, heavy.out, placement.out, the lines
# "fact:" of the three in facts.out, the load of the machine every two minutes in monitor.out.
#
# What it needs: no .wslconfig. The brokers are sized for the 31 GiB that WSL gives by default
# (a heap of 2 GiB, a young generation of 300 MiB, 12 of them), which holds 100,000 partitions in
# factor 3 only if the maps of a broker stay under vm.max_map_count (each replica holds two): the
# test measures it at each tier and stops at the last tier that fits, and says so in "fact:". KC_*
# variables set the brokers, KONCIERGE_HEAVY_* the test (see heavy_test.go).
set -uo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)
# Both places, in this order, blocking: the heavy bench leaves no room for another one.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
flock 7
flock 8
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
pass=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass}
mkdir -p "$pass"
: > "$pass/facts.out"
bench_started=

cleanup() {
	trap - EXIT
	cd "$root"
	[ -n "${monitor_pid:-}" ] && kill "$monitor_pid" 2> /dev/null
	if [ -n "$bench_started" ]; then
		# These resources are for this pass only: the next make banc-up starts light.
		make banc-stop
		docker compose -f banc-consoles/compose.yaml --profile consoles down -v
		left=$(docker ps --format '{{.Names}}' | grep -E '^(kafka-[abc]-[1-4]|host-[abc]|kc-ldap)$' || true)
		[ -z "$left" ] && echo "bench stopped and removed" || echo "BENCH STILL RUNNING: $left"
	fi
	grep -h 'fact:' "$pass"/marks.out "$pass"/heavy.out "$pass"/placement.out >> "$pass/facts.out" 2> /dev/null
	date -u +'ended %F %T UTC'
}
trap cleanup EXIT
date -u +'started %F %T UTC' | tee -a "$pass/monitor.out"

# The cost of a write of the marks needs no bench.
nice -n 15 env KONCIERGE_LOAD=1 go test -count=1 -run 'TestMarksWriteCost$' -v -timeout 1h ./internal/collector/ > "$pass/marks.out" 2>&1
echo "exit=$?" >> "$pass/marks.out"

nice -n 15 go test -c -tags bench -o "$pass/recette.test" ./recette/ || exit 1
export KC_BROKER_HEAP=${KC_BROKER_HEAP:-2g} KC_BROKER_MEM=${KC_BROKER_MEM:-2800m} KC_BROKER_CPUS=${KC_BROKER_CPUS:-1} KC_BROKER_THREADS=${KC_BROKER_THREADS:-4}
export KC_BROKER_JVM=${KC_BROKER_JVM:--XX:+UseSerialGC -Xmn300m -XX:TieredStopAtLevel=1 -XX:+ExitOnOutOfMemoryError}
export KC_BROKER_SESSION_MS=${KC_BROKER_SESSION_MS:-900000} KC_BROKER_INDEX_BYTES=${KC_BROKER_INDEX_BYTES:-10485760}
bench_started=1
nice -n 15 make banc-up || exit 1
# The workstation has to stay usable: a cap under the 1 CPU of a broker (about 7 cores for the twelve), noted next to every figure.
for b in $(docker ps --format '{{.Names}}' | grep -E '^kafka-[abc]-[1-4]$'); do docker update --cpus "${KC_BROKER_CPU_CAP:-0.6}" "$b" > /dev/null; done

(while sleep 120; do
	date -u +'%T'
	free -m | awk '/^Mem:/ { print "  memory used " $3 " available " $7 }'
	uptime | sed 's/.*load/  load/'
	docker stats --no-stream --format '  {{.Name}} {{.CPUPerc}} {{.MemUsage}}' 2> /dev/null | sort | tr '\n' ';'
	echo
done >> "$pass/monitor.out") &
monitor_pid=$!

cd recette
KONCIERGE_HEAVY=1 KONCIERGE_HEAVY_TOPICS=${KONCIERGE_HEAVY_TOPICS:-6250,12500,25000} \
	nice -n 15 "$pass/recette.test" -test.run 'TestRealHeavy$' -test.v -test.count=1 -test.timeout 12h > "$pass/heavy.out" 2>&1
echo "exit=$?" >> "$pass/heavy.out"
docker stats --no-stream --format '{{.Name}} {{.CPUPerc}} {{.MemUsage}}' >> "$pass/heavy.out"

# KONCIERGE_HEAVY_PLACEMENT=0 leaves the placement out (the v12 measures the collection only).
if [ "${KONCIERGE_HEAVY_PLACEMENT:-1}" != 0 ]; then
	KONCIERGE_SCALE_PLACEMENT=1 KONCIERGE_SCALE_TOPICS=${KONCIERGE_PLACEMENT_TOPICS:-20000} \
		nice -n 15 "$pass/recette.test" -test.run 'TestRealPlacement$' -test.v -test.count=1 -test.timeout 8h > "$pass/placement.out" 2>&1
	echo "exit=$?" >> "$pass/placement.out"
	docker stats --no-stream --format '{{.Name}} {{.CPUPerc}} {{.MemUsage}}' >> "$pass/placement.out"
fi

tail -n 1 "$pass/heavy.out" "$pass/placement.out" 2> /dev/null
