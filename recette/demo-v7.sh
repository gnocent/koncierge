#!/usr/bin/env bash
# Starts the demo of recette/demo-v7.yaml: four simulated clusters with an
# authorizer, its ACLs, SCRAM accounts and quotas, and three teams, to judge the
# Security screen, the preview of an ACL and the view by team. No replay, so
# the server answers in a second. Then a few actions through the API, so that
# the journal and the Security screen have something to show: a producer recipe,
# a quota, three entries of the catalogue and a copy of a topic. No SCRAM
# account: the password that Koncierge generates would appear in the output.
# The key of OpenRouter is read by koncierge from ~/.config/koncierge/openrouter.key,
# never copied; without it, the MCP server alone. KONCIERGE_BIN is the binary to
# run (bin/koncierge by default). The server stops with this script. Run it from
# WSL after make build.
set -euo pipefail
cd "$(dirname "$0")/.."
bin=${KONCIERGE_BIN:-bin/koncierge}
base=http://127.0.0.1:8090
# The actions below write: never aim them at a server that is already there.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base already answers: stop that server first" >&2
	exit 1
fi
key="$HOME/.config/koncierge/openrouter.key"
config=$(mktemp --suffix=.yaml)
if [ -s "$key" ]; then
	sed "s|KEYFILE|$key|" recette/demo-v7.yaml > "$config"
else
	echo "no key in $key: the MCP server without the panel"
	# from url to the clusters: the endpoint and its models
	sed '/^  url:/,/^clusters:/{/^clusters:/!d}' recette/demo-v7.yaml > "$config"
fi
data=/tmp/koncierge-demo-v7
cookies=$(mktemp)
rm -rf "$data"
"$bin" serve -config "$config" > /tmp/koncierge-demo-v7.log 2>&1 &
server=$!
trap 'rm -f "$config" "$cookies"; kill $server 2> /dev/null || true' EXIT INT TERM
for _ in $(seq 1 60); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see /tmp/koncierge-demo-v7.log" >&2; exit 1; }
	curl -sf "$base/api/v1/clusters/zones/teams" > /dev/null && break
	sleep 0.5
done

csrf=$(curl -s -c "$cookies" -b "$cookies" "$base/api/v1/session" | jq -r '.csrf // ""')
send() { # method url body
	curl -s -c "$cookies" -b "$cookies" -X "$1" -H 'Content-Type: application/json' \
		-H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $csrf" -d "$3" "$base/api/v1/clusters/$2"
}
act() { # cluster body: the preview, then the run of what it showed
	local plan run
	plan=$(send POST "$1/actions/plan" "$2")
	run=$(jq -c --argjson p "$plan" '. + {fingerprint: $p.fingerprint, confirm: ($p.confirm // "")}' <<< "$2")
	echo "$1 $(jq -r .kind <<< "$2"): $(send POST "$1/actions/execute" "$run" | jq -c '.result // .error // .')"
}
catalog() { # cluster topic description tag...
	local body
	body=$(jq -cn --arg d "$3" '{description: $d, tags: $ARGS.positional}' --args "${@:4}")
	echo "$1 catalog $2: $(send PUT "$1/topics/$2/catalog" "$body" | jq -c 'if .topic then {topic, tags} else . end')"
}
act zones '{"kind":"acl.create","recipe":{"kind":"producer","principal":"User:payments-reconciler","topic":"payments.ledger","idempotent":true}}'
act zones '{"kind":"quota.set","entity":[{"type":"user","name":"payments-reconciler"}],"limits":{"producer_byte_rate":5242880}}'
act zones '{"kind":"topic.copy","source":"payments.ledger","topic":"payments.ledger-test"}'
catalog zones payments.ledger "Grand livre des paiements : une écriture comptable par message, clé = identifiant du compte." compta critique
catalog zones catalog.snapshots "Instantanés compactés du catalogue produit, relus par l'indexeur de recherche." catalogue compacte
catalog datacenters billing.invoices "Factures émises, lues par le service d'envoi par courrier." facturation donnees-clients
echo "ready: $base"
wait $server
