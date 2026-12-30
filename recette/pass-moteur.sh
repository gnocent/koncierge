#!/usr/bin/env bash
# Criterion 5 of the v4 on a real Kafka, in WSL: the leaders balanced by orders
# alone, a topic then the cluster, against kafka-topics.sh (TestRealLeaders);
# the rule of the hosts within each rack, rack a on one host, a factor of 6
# (TestRealHostsInRacks); a rebalance on the produced rate, then disk and
# replicas, after four minutes of traffic, applied and read back with
# kafka-topics.sh (TestRealMulticriteria). The bench at its usual size is
# enough, and is stopped after. The output is in KONCIERGE_PASS_DIR,
# /tmp/koncierge-pass by default: moteur.out.
set -uo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
pass=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass}
mkdir -p "$pass"

make banc-up
go test -tags bench -count=1 -run 'TestRealLeaders|TestRealHostsInRacks|TestRealMulticriteria' -v -timeout 30m ./recette/ > "$pass/moteur.out" 2>&1
rc=$?
echo "exit=$rc" >> "$pass/moteur.out"
make banc-stop

tail -n 1 "$pass/moteur.out"
exit "$rc"
