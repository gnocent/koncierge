#!/usr/bin/env bash
# Criterion 4 of the v4 on a real Kafka, in WSL: the producers of orders
# counted as kafka-transactions.sh describe-producers sees them, and the rack
# of a consumer read from its group (TestRealFlow). The bench at its usual size
# is enough, and is stopped after. The output is in KONCIERGE_PASS_DIR,
# /tmp/koncierge-pass by default: flux.out.
set -uo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
pass=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass}
mkdir -p "$pass"

make banc-up
go test -tags bench -count=1 -run TestRealFlow -v -timeout 10m ./recette/ > "$pass/flux.out" 2>&1
rc=$?
echo "exit=$rc" >> "$pass/flux.out"
make banc-stop

tail -n 1 "$pass/flux.out"
exit "$rc"
