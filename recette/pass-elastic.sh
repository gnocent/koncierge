#!/usr/bin/env bash
# The export of Koncierge to a real Elasticsearch 8.19 with its security on, in WSL (criterion 8 of
# the v9; recette/pass-export.sh plays the export for two versions with a collector of OTLP, this
# one plays what it does not: HTTPS with the CA of the node, a user that is not a superuser, the
# templates in version 3, the metrics of the agents, the lifecycle). One node of Elasticsearch
# (single node, 512 MB of heap), which makes a CA of its own; a role and a user that hold only
# what Koncierge needs (monitor, manage_ilm and manage_index_templates, and on koncierge-*
# auto_configure, create_index, create_doc, view_index_metadata); Koncierge, on a simulated
# cluster whose agents of metrics are simulated too (sim: agents), exporting every 15 s with that
# user (username, password_file) and the CA (ca_file):
#   - koncierge check reaches the node and says it accepts the export;
#   - the three index templates are installed in their version 3, koncierge-metrics and
#     koncierge-lag are time series data streams, koncierge-events a standard one;
#   - the documents kafka.broker.* and system.* (cpu, memory, filesystem, diskio, network) are
#     accepted in the time series, and those of the latest period equal what the API of Koncierge
#     gives at their date;
#   - the policy of the lifecycle is given a rollover of 40 s by that same user (the policy runs
#     with the rights of whoever last put it), the data stream rolls over by itself twice, and once
#     more by hand, while Koncierge goes on writing: Elasticsearch holds exactly the documents
#     that Koncierge counts as taken, none refused, none twice; every period holds the same
#     documents by dataset, across the rollovers; the lifecycle explained by Elasticsearch has no
#     step in error;
#   - the passwords are not in the log of Koncierge nor in its data directory.
#
#   recette/pass-elastic.sh [image]      default: docker.elastic.co/elasticsearch/elasticsearch:8.19.23
#
# Needs docker and Go, and the image already here (never pulled). One pass takes about 6
# minutes; the test runs at nice 15 (the workstation is limited by its CPU). The test builds its
# own copy of the binary of Koncierge (TestMain). Environment: KONCIERGE_PASS_DIR is the working
# directory (/tmp/koncierge-pass-elastic: the log stays there). The lines "fact:" of the test,
# the findings of the run, are printed at the end. Whatever happens, the container of
# Elasticsearch (kc-es-trial) is removed with its volume. Exit status 0 when the test passed.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-elastic}
image=${1:-docker.elastic.co/elasticsearch/elasticsearch:8.19.23}
mkdir -p "$work"
if ! docker image inspect "$image" > /dev/null 2>&1; then
	echo "$image is not here, and images are never pulled"
	exit 2
fi
bench_down() { docker rm -fv kc-es-trial > /dev/null 2>&1 || true; }
trap bench_down EXIT
bench_down
log="$work/$(tr '/:' '--' <<< "$image").log"
echo "=== $image ==="
start=$SECONDS
status=0
KC_ES_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 30m -v \
	-run '^TestElasticsearchHTTPSAndRollover$' ./recette/ > "$log" 2>&1 || status=$?
bench_down
grep -E '^(--- |ok|FAIL|PASS)' "$log" || true
echo "findings:"
grep -E '^ +elastic_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +elastic_test.go:[0-9]+: fact: /  - /' || true
if [ $status -ne 0 ]; then
	echo "the first lines of the failure (the whole log is $log):"
	grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 30 || true
	echo "FAIL ($((SECONDS - start)) s)"
	exit 1
fi
echo "PASS ($((SECONDS - start)) s)"
