#!/usr/bin/env bash
# Starts the demo of recette/demo-v6.yaml, the v5 one with the alerts: each
# confirmed alert gets its diagnosis, then the comment of the assistant. An
# empty history (a replay only writes into an empty one), the 12 hours
# replayed in about 4 minutes, then a few actions so that the journal and the
# moves have something to show. The key of OpenRouter is read by koncierge
# from ~/.config/koncierge/openrouter.key, never copied; without it, the MCP
# server alone. The server stops with this script. Run it from WSL after make
# build.
set -euo pipefail
cd "$(dirname "$0")/.."
key="$HOME/.config/koncierge/openrouter.key"
config=$(mktemp --suffix=.yaml)
if [ -s "$key" ]; then
	sed "s|KEYFILE|$key|" recette/demo-v6.yaml > "$config"
else
	echo "no key in $key: the MCP server without the panel"
	# from url to the clusters: the endpoint and its models
	sed '/^  url:/,/^clusters:/{/^clusters:/!d}' recette/demo-v6.yaml > "$config"
fi
data=/tmp/koncierge-demo-v6
base=http://127.0.0.1:8090
cookies=$(mktemp)
rm -rf "$data"
bin/koncierge serve -config "$config" > /tmp/koncierge-demo-v6.log 2>&1 &
server=$!
trap 'kill $server 2> /dev/null' EXIT INT TERM
for _ in $(seq 1 60); do curl -sf "$base/healthz" > /dev/null && break; sleep 0.5; done
echo "replaying the last 12 hours..."
sleep 260

csrf=$(curl -s -c "$cookies" -b "$cookies" "$base/api/v1/session" | jq -r '.csrf // ""')
post() { # cluster path body
	curl -s -c "$cookies" -b "$cookies" -X POST -H 'Content-Type: application/json' \
		-H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $csrf" -d "$3" "$base/api/v1/clusters/$1/actions/$2"
}
act() { # cluster body: the preview, then the run of what it showed
	local plan run
	plan=$(post "$1" plan "$2")
	run=$(jq -c --argjson p "$plan" '. + {fingerprint: $p.fingerprint, confirm: ($p.confirm // "")}' <<< "$2")
	echo "$1 $(jq -r .kind <<< "$2"): $(post "$1" execute "$run" | jq -c '.result // .error // .')"
}
act zones '{"kind":"topic.create","topic":"checkout.returns","partitions":6,"replication":3}'
act zones '{"kind":"message.produce","topic":"checkout.returns","key":"order-1042","value":"{\"status\":\"returned\"}"}'
act zones '{"kind":"topic.config","topic":"catalog.snapshots","config":{"min.compaction.lag.ms":"60000"}}'
act zones '{"kind":"placement.move","topic":"payments.ledger","from":[1],"brokers":[2,3,4,5,6,7,8,9,10,11,12]}'
act datacenters '{"kind":"placement.leaders"}'
act salle '{"kind":"offsets.reset","group":"web-reporting","to":"earliest","force":true}'
act salle '{"kind":"placement.leaders","balance":true}'
echo "ready: $base"
wait $server
