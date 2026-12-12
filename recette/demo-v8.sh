#!/usr/bin/env bash
# Starts the demo of recette/demo-v8.yaml: a simulated cluster with a simulated
# Schema Registry and a simulated Kafka Connect, and one without, to judge the
# Schemas screen and the difference of two versions, a decoded message (Avro and
# Protobuf), the Connect screen (a connector that failed, a configuration with
# its secrets masked) and the preview of a replay. It creates the topic that the
# replay writes to, prints the facts behind each link as the API says them, then
# the links. Nothing real is joined and the key of OpenRouter is not read: there
# is no assistant here. KONCIERGE_BIN is the binary to run (bin/koncierge by
# default). The server stops with this script. Run it from WSL after make build.
set -euo pipefail
cd "$(dirname "$0")/.."
bin=${KONCIERGE_BIN:-bin/koncierge}
base=http://127.0.0.1:8090
api=$base/api/v1/clusters/atelier
# The actions below write: never aim them at a server that is already there.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base already answers: stop that server first" >&2
	exit 1
fi
data=/tmp/koncierge-demo-v8
log=/tmp/koncierge-demo-v8.log
cookies=$(mktemp)
rm -rf "$data"
"$bin" serve -config recette/demo-v8.yaml > "$log" 2>&1 &
server=$!
trap 'rm -f "$cookies"; kill $server 2> /dev/null || true' EXIT INT TERM
for _ in $(seq 1 60); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }
	curl -sf "$api/schemas" > /dev/null && break
	sleep 0.5
done

csrf=$(curl -s -c "$cookies" -b "$cookies" "$base/api/v1/session" | jq -r '.csrf // ""')
get() { curl -s "$api/$1"; }
post() { # path body
	curl -s -c "$cookies" -b "$cookies" -X POST -H 'Content-Type: application/json' \
		-H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $csrf" -d "$2" "$api/$1"
}
act() { # body: the preview, then the run of what it showed
	local plan run
	plan=$(post actions/plan "$1")
	run=$(jq -c --argjson p "$plan" '. + {fingerprint: $p.fingerprint, confirm: ($p.confirm // "")}' <<< "$1")
	echo "$(jq -r .kind <<< "$1"): $(post actions/execute "$run" | jq -c '.result // .error // .')"
}

# The topic that the replay writes to: as many partitions as orders, so that each
# message keeps its partition.
act "$(jq -cn --argjson n "$(get topics/orders | jq '.partitions | length')" '{kind: "topic.create", topic: "orders-rejeu", partitions: $n, replication: 3}')"

echo
echo "what the links show:"
get schemas/orders-value | jq -r '"  Schemas:  orders-value, \(.type), versions \(.versions | join(", ")), level \(.level.effective)"'
get schemas/orders-value/versions/2 | jq -r '"  Schemas:  version 2 adds the field channel: \(.schema | contains("channel"))"'
get 'topics/orders/messages?partition=2&offset=100&limit=1' | jq -r '.items[0] | "  Messages: orders 2/\(.offset) is \(.value.schema.type), \(.value.schema.subject) v\(.value.schema.version)"'
get 'topics/payments/messages?partition=0&offset=0&limit=1' | jq -r '.items[0] | "  Messages: payments 0/\(.offset) is \(.value.schema.type), \(.value.schema.subject) v\(.value.schema.version)"'
get connect | jq -r '"  Connect:  \(.counts.ALL) connectors, \(.counts.FAILED) failed, \(.counts.PAUSED) paused"'
get connect/main/audit-sink | jq -r '[.tasks[] | select(.state == "FAILED")][0] | "  Connect:  audit-sink, task \(.id) FAILED: \(.trace | split("\n")[0])"'
get issues | jq -r '.items[] | select(.kind == "connector_failed") | "  Connect:  among the problems of the cluster: \(.subject), \(.severity)"'
get connect/main/orders-source | jq -r '"  Connect:  orders-source, connection.password = \(.config["connection.password"])"'
post actions/plan '{"kind":"topic.replay","topic":"orders","target":"orders-rejeu","only":[2],"start":"100","end":"140"}' \
	| jq -r '"  Replay:   preview of orders 2/100-140 to orders-rejeu: \(.after.messages) messages, \(.after.bytes) bytes, \(.after.groups | length) groups read the target"'

echo
echo "ready: $base"
echo "  Schemas:  $base/c/atelier/schemas?subject=orders-value&with=1"
echo "            (all the subjects: $base/c/atelier/schemas)"
echo "  Messages: Avro     $base/c/atelier/t/orders?tab=messages&partition=2&offset=100"
echo "            Protobuf $base/c/atelier/t/payments?tab=messages&partition=0&offset=0"
echo "  Connect:  failed   $base/c/atelier/connect?connect=main&connector=audit-sink"
echo "            masked   $base/c/atelier/connect?connect=main&connector=orders-source"
echo "  Replay:   $base/c/atelier/t/orders, Rejouer, target orders-rejeu, Aperçu"
echo "  Without:  $base/c/banc (no Schemas tab, no Connect screen)"
wait $server
