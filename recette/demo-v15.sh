#!/usr/bin/env bash
# Starts the demo of recette/demo-v15.yaml: three simulated clusters, to judge by eye what v15 adds. `manuel` is the preset
# manual read through the stream of __consumer_offsets, `sans-flux` the same judged on the captures, `controleurs` a cluster
# whose quorum is three dedicated controllers. One local account, ops, with one fixed password, demo-v15-pass, printed at the
# end (simulated data, no real secret). It needs neither Kafka nor Docker. KONCIERGE_BIN is the binary to run (bin/koncierge
# by default), KONCIERGE_HOST the address put in the links (localhost by default). The server stops with this script.
# Run it after make build.
set -euo pipefail
cd "$(dirname "$0")/.."
bin=${KONCIERGE_BIN:-bin/koncierge}
port=8100
host=${KONCIERGE_HOST:-localhost}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
for tool in curl jq; do
	command -v "$tool" > /dev/null || { echo "$tool is required" >&2; exit 1; }
done
# Never read another server's answers as the demo's.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base already answers: stop that server first" >&2
	exit 1
fi
data=/tmp/koncierge-demo-v15
log=/tmp/koncierge-demo-v15.log
jar=$(mktemp /tmp/koncierge-demo-v15-jar.XXXXXX)
rm -rf "$data"
mkdir -p "$data"
pass=demo-v15-pass # simulated data only
KONCIERGE_PASSWORD=$pass "$bin" user add ops -role none -cluster manuel=operator,sans-flux=operator,controleurs=operator -config recette/demo-v15.yaml > /dev/null

"$bin" serve -config recette/demo-v15.yaml > "$log" 2>&1 &
server=$!
stop() { kill "$server" 2> /dev/null || true; rm -f "$jar"; }
trap stop EXIT INT TERM
for _ in $(seq 1 60); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge does not answer, see $log" >&2; exit 1; }
jq -n --arg p "$pass" '{name: "ops", password: $p}' |
	curl -sf -c "$jar" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login" > /dev/null ||
	{ echo "ops could not sign in, see $log" >&2; exit 1; }
get() { curl -sf -b "$jar" -H 'X-Requested-With: koncierge' "$api/$1"; }

# The replay of 15 minutes takes 30 s: wait until nightly-export is judged stopped on manuel.
echo "waiting for the simulated clusters (about 30 s)..."
state=""
for _ in $(seq 1 90); do
	state=$(get clusters/manuel/groups/nightly-export 2> /dev/null | jq -r '.summary.active // empty' 2> /dev/null || true)
	[ "$state" = inactive ] && break
	sleep 1
done
[ "$state" = inactive ] || echo "note: nightly-export is not judged stopped yet ($state); the pages below still show the other states" >&2
lost=$(get clusters/controleurs/issues | jq -r '[.items[]? | select(.kind == "broker_lost")] | length' 2> /dev/null || echo "?")

cat <<MSG

Koncierge v15 demo: $link  (account ops, password $pass)
What to look at:
  1. $link/c/manuel/g/ledger-sink : badge « Affectation manuelle », « Dernière avancée », zone « Partitions commitées », no problem.
  2. $link/c/manuel/g/fraud-feed : one partition in amber « ne commite plus » ; « Âge du plus ancien non lu » next to « Rattrapage estimé ».
  3. $link/c/manuel/g/nightly-export : stopped after 3 min, « arrêté avec du retard » ; on ledger-sink, Repositionner shows the warning « Ce consommateur lit encore ».
  4. $link/c/sans-flux/g/nightly-export : judged on the positions, « arrêté ou bloqué, indiscernable ».
  5. $link/c/manuel/org?tab=groups : blocks « Coordination » and « Activité » with their counts.
  6. $link/c/controleurs : no lost broker on the home page (broker_lost found by the API: $lost).
Ctrl-C stops the server.
MSG
wait "$server"
