#!/usr/bin/env bash
# Step 2a of lot 3: what the series of every node of a flow cost on `large` and `wide`, at 24 h and at
# 15 d, cold then hot, against the barrier (a request under 1 s with its series, a heap within 10 % of the heap at rest). One command,
# to run with the machine at rest: it compiles the test of internal/clusters/flowseries_load_test.go, plays it under nice, and writes the log
# in the folder of the measures. Nothing of it is a check of the code: it is a measure that decides whether step 2b goes on as planned.
#   recette/mesure-flux-series.sh            the real measure (25,000 topics, 2,000 groups, 15 days of series; about half an hour)
#   KONCIERGE_LOAD_SCALE=200 KONCIERGE_LOAD_DAYS=3 recette/mesure-flux-series.sh      a check that the test runs, which is not a measure
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
M=${KONCIERGE_MESURES:-../Koncierge-donnees/mesures-v28}
mkdir -p "$M/tmp"
bin=$M/flowseries-load
log=$M/flowseries-2a-$(date +%Y%m%d-%H%M).log
cd "$here"
nice -n 5 go test -c -o "$bin" ./internal/clusters/
echo "log: $log"
TMPDIR=$M/tmp KONCIERGE_LOAD=1 nice -n 15 "$bin" -test.run 'TestLoadFlowSeriesCost' -test.v -test.count=1 -test.timeout 3h 2>&1 | tee "$log"
grep -E 'BARRIER|^(--- |ok|FAIL|PASS)' "$log" | tail -20
