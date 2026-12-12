#!/usr/bin/env bash
# v32, lot F1c, step 0: the facts of the end of the reassignments, on the bench of the offsets, in the images given (default 3.9.2 then 4.4.0).
# The bench is stopped at the end. Usage: bash recette/pass-f1c.sh [3.9.2 4.4.0] (from the repository root).
set -uo pipefail
cd "$(dirname "$0")/.."
versions=("$@")
[ ${#versions[@]} -eq 0 ] && versions=(3.9.2 4.4.0)
export KC_VERSIONS="${versions[*]}"
exec flock /tmp/kc-banc.lock bash -c '
for v in $KC_VERSIONS; do
	echo "=== apache/kafka:$v"
	(cd recette && KC_KAFKA_IMAGE=apache/kafka:$v nice go test -tags bench -count=1 -timeout 40m -run TestF1cFactsOfTheEnd -v . 2>&1 | grep -E "fact:|--- |FAIL|ok |panic|rror")
done
make banc-stop
'
