#!/usr/bin/env bash
# Criterion 3 of the v4 on a real Kafka, in WSL: the reading of orders passes
# from analytics, stopped, to a new group, against kafka-consumer-groups.sh
# (TestRealTransfer). The bench at its usual size is enough, and is stopped
# after. The output is in KONCIERGE_PASS_DIR, /tmp/koncierge-pass by default:
# transfer.out.
set -uo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
pass=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass}
mkdir -p "$pass"

make banc-up
go test -tags bench -count=1 -run TestRealTransfer -v -timeout 10m ./recette/ > "$pass/transfer.out" 2>&1
rc=$?
echo "exit=$rc" >> "$pass/transfer.out"
make banc-stop

tail -n 1 "$pass/transfer.out"
exit "$rc"
