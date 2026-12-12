#!/usr/bin/env bash
# v31, lot F2, step 0: the facts of the restarts, on the main bench, in 3.9.2 then 4.4.0 (kafka-a-1; the machine only in 4.4.0).
# The bench is stopped at the end. Usage: bash recette/pass-f2.sh (from the repository root).
set -uo pipefail
cd "$(dirname "$0")/.."
exec flock /tmp/kc-banc.lock bash -c '
for img in apache/kafka:3.9.2 apache/kafka:4.4.0; do
	echo "=== $img"
	(cd recette && KC_KAFKA_IMAGE=$img nice go test -tags bench -count=1 -timeout 40m -run TestF2FactsOfRestarts -v . 2>&1 | grep -E "fact:|--- |FAIL|ok ")
done
make banc-stop
'
