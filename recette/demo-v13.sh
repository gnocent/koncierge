#!/usr/bin/env bash
# Starts the demo of recette/demo-v13.yaml: two simulated clusters, to judge by eye the two
# guard-rails of v13. `approvals` submits its destructive and security actions to the
# agreement of a second operator: the script has `auteur` ask for the deletion of the topic
# archives.ventes-2024 (plan, then execute, through the API), so that `approbateur` finds the
# request waiting, and the counter on the tab Approvals, as soon as it signs in. `atelier` holds
# the topic masked.paiements, written by `dpo` (message.produce, JSON messages with a card, a
# customer, a key and two headers) under rules that hide six fields, each by a different method:
# `auteur` and `approbateur` (operators of both clusters) read it masked, `dpo` (exempted) reads it in the clear. The simulated
# topics hold no structured message of their own worth masking, hence this topic. Accounts are
# local, created here with one fixed password, demo-v13-pass, printed at the end (simulated data,
# no real secret). It needs neither Kafka nor Docker.
# KONCIERGE_BIN is the binary to run (bin/koncierge by default), KONCIERGE_HOST the address put
# in the links (localhost by default). The server stops with this script.
# Run it after make build.
set -euo pipefail
cd "$(dirname "$0")/.."
bin=${KONCIERGE_BIN:-bin/koncierge}
port=8099
host=${KONCIERGE_HOST:-localhost}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
for tool in curl jq openssl; do
	command -v "$tool" > /dev/null || { echo "$tool is required" >&2; exit 1; }
done
# Never read another server's answers as the demo's.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base already answers: stop that server first" >&2
	exit 1
fi
data=/tmp/koncierge-demo-v13
log=/tmp/koncierge-demo-v13.log
jars=$(mktemp -d /tmp/koncierge-demo-v13-jars.XXXXXX)
rm -rf "$data"
mkdir -p "$data"

# Three accounts, all operators (reading messages needs it): dpo everywhere, in the clear (exempted);
# auteur and approbateur on `approvals` and `atelier` only, where the masking hides fields from them.
pass() { echo "demo-v13-pass"; }  # simulated data only: one easy password for every account
declare -A secret=([dpo]=$(pass) [auteur]=$(pass) [approbateur]=$(pass))
add() { KONCIERGE_PASSWORD=${secret[$1]} "$bin" user add "$@" -config recette/demo-v13.yaml > /dev/null; }
add dpo -role operator
add auteur -role none -cluster approvals=operator,atelier=operator
add approbateur -role none -cluster approvals=operator,atelier=operator

"$bin" serve -config recette/demo-v13.yaml > "$log" 2>&1 &
server=$!
stop() { kill "$server" 2> /dev/null || true; rm -rf "$jars"; }
trap stop EXIT INT TERM
alive() { kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }; }
for _ in $(seq 1 60); do
	alive
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge does not answer, see $log" >&2; exit 1; }

# One cookie jar per account. Calls that write carry the header and the token the server asks of a page.
login() {
	jq -n --arg n "$1" --arg p "${secret[$1]}" '{name: $n, password: $p}' |
		curl -sf -c "$jars/$1" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login" > /dev/null ||
		{ echo "$1 could not sign in, see $log" >&2; exit 1; }
}
get() { curl -s -b "$jars/$1" "$api/$2"; } # account path
post() { # account path body
	local csrf
	csrf=$(get "$1" session | jq -r '.csrf // ""')
	curl -s -b "$jars/$1" -X POST -H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' -d "$3" "$api/$2"
}
# An action as an account: its plan, then its execution on the fingerprint (and the name to type again). The
# answer's HTTP status. The cluster refreshes behind a creation: the plan is asked again until its preview is
# the one that executes (plan_stale), or until the topic is seen (no fingerprint).
act() { # account cluster body [execute-only fields, a JSON object: the reason of a request]
	local plan fp confirm csrf code=000 more=${4:-}
	[ -n "$more" ] || more='{}'
	for _ in $(seq 1 20); do
		plan=$(post "$1" "clusters/$2/actions/plan" "$3")
		fp=$(jq -r '.fingerprint // empty' <<< "$plan")
		if [ -n "$fp" ]; then
			confirm=$(jq -r '.confirm // empty' <<< "$plan")
			csrf=$(get "$1" session | jq -r '.csrf // ""')
			code=$(jq -c --arg fp "$fp" --arg confirm "$confirm" --argjson more "$more" '. + $more + {fingerprint: $fp} + (if $confirm == "" then {} else {confirm: $confirm} end)' <<< "$3" |
				curl -s -o "$jars/last.json" -w '%{http_code}' -b "$jars/$1" -X POST -H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' -d @- "$api/clusters/$2/actions/execute")
			[ "$(jq -r '.code // empty' "$jars/last.json")" = plan_stale ] || { echo "$code"; return; }
		else
			echo "$plan" > "$jars/last.json"
		fi
		sleep 1
	done
	echo "$code"
}
for u in dpo auteur approbateur; do login "$u"; done

# The topic masked.paiements of `atelier`: customers with a card number, an e-mail, a name, an income,
# a key and two headers (one of them a secret), then a text that is not JSON, hidden whole.
echo "writing the topic masked.paiements on atelier..."
[ "$(act dpo atelier '{"kind":"topic.create","topic":"masked.paiements","partitions":1,"replication":3}')" = 200 ] ||
	{ echo "the topic masked.paiements was not created: $(cat "$jars/last.json")" >&2; exit 1; }
produce() { # key value headers
	local body
	body=$(jq -nc --arg k "$1" --arg v "$2" --argjson h "$3" '{kind: "message.produce", topic: "masked.paiements", partition: 0, key: $k, value: $v, headers: $h}')
	[ "$(act dpo atelier "$body")" = 200 ] || { echo "a message was not produced: $(cat "$jars/last.json")" >&2; exit 1; }
}
payment() { # id pan email name income
	jq -nc --arg id "$1" --arg pan "$2" --arg mail "$3" --arg name "$4" --argjson inc "$5" \
		'{payment_id: $id, amount: 42.5, currency: "EUR", card: {pan: $pan, expiry: "11/28"}, customer: {name: $name, email: $mail, income: $inc}, merchant: {id: "m-1042"}}'
}
produce auth-7f3c9e21 "$(payment p-0001 4242424242424242 jane.doe@example.com 'Jane Doe' 54000)" '{"x-api-token":"tok_live_9f8e7d6c5b4a","x-trace-id":"5e1d-0b9c"}'
produce auth-2b90d417 "$(payment p-0002 4111111111111881 m.smith@example.org 'Marie Smith' 38250)" '{"x-api-token":"tok_live_1a2b3c4d5e6f","x-trace-id":"7a02-4411"}'
produce auth-c04e55a8 "$(payment p-0003 5500005555555559 lucas.martin@example.fr 'Lucas Martin' 61200)" '{"x-api-token":"tok_live_0f0e0d0c0b0a","x-trace-id":"91c3-7e20"}'
produce auth-8d17e6b3 "$(payment p-0004 378282246310005 a.dupont@example.com 'Anne-Sophie Dupont' 47800)" '{"x-api-token":"tok_live_a1b2c3d4e5f6","x-trace-id":"c8d9-2f13"}'
produce plain-1 'not json: jane.doe@example.com' '{}'

# The request that waits on `approvals`: auteur asks for the deletion of a topic of his own (a creation is
# not submitted, a deletion is: it is destructive).
echo "submitting the deletion of archives.ventes-2024 on approvals..."
[ "$(act auteur approvals '{"kind":"topic.create","topic":"archives.ventes-2024","partitions":3,"replication":3}')" = 200 ] ||
	{ echo "the topic archives.ventes-2024 was not created: $(cat "$jars/last.json")" >&2; exit 1; }
[ "$(act auteur approvals '{"kind":"topic.delete","topic":"archives.ventes-2024"}' '{"reason":"Archive 2024 migrée vers le stockage froid"}')" = 202 ] ||
	{ echo "the deletion was not submitted (202 expected): $(cat "$jars/last.json")" >&2; exit 1; }
# A second one, for the reviewer to refuse (a reason is required) while the first is approved.
[ "$(act auteur approvals '{"kind":"topic.create","topic":"brouillons.essais-q3","partitions":1,"replication":3}')" = 200 ] ||
	{ echo "the topic brouillons.essais-q3 was not created: $(cat "$jars/last.json")" >&2; exit 1; }
[ "$(act auteur approvals '{"kind":"topic.delete","topic":"brouillons.essais-q3"}' '{"reason":"Essais du troisième trimestre terminés"}')" = 202 ] ||
	{ echo "the second deletion was not submitted (202 expected): $(cat "$jars/last.json")" >&2; exit 1; }

# What the demo says it shows, read back as the API gives it.
echo
echo "what the links show:"
get approbateur clusters/approvals/approvals | jq -r '"  approvals, as approbateur: \(.counts.pending) request waiting: " + ([.items[] | select(.state == "pending") | "#\(.id) \(.kind) \(.target) by \(.author), can_decide \(.can_decide)"] | join(", "))'
for who in auteur dpo; do
	get "$who" "clusters/atelier/topics/masked.paiements/messages?partition=0&offset=0&limit=1" | jq -r --arg who "$who" '.items[0] | "  masked.paiements offset 0, as \($who): key \(.key.text // .key), pan \((.value.text | fromjson).card.pan), email \((.value.text | fromjson).customer.email), name \((.value.text | fromjson).customer.name)"'
done

echo
echo "ready: $link (sign in with one of these accounts, simulated data, nothing real)"
echo "  auteur       ${secret[auteur]}   operator of approvals and atelier, asked for the deletion, masked"
echo "  approbateur  ${secret[approbateur]}   operator of approvals and atelier, decides it, masked"
echo "  dpo          ${secret[dpo]}   operator everywhere, exempted from the masking (reads in the clear)"
echo "  What to look at (about 10 minutes)"
echo "    1. $link/c/approvals as approbateur: tab Approvals with its counter, the request to delete archives.ventes-2024, its two previews; approve it (type the name again): the topic is deleted under approbateur's name; refuse the second one, brouillons.essais-q3 (a reason is required). As auteur, the same request can be withdrawn."
echo "    2. $link/c/atelier/t/masked.paiements?tab=messages as auteur, then as dpo: card number last-4, e-mail, initials of the name, income at 0, first letter of the key, the token header all hidden, and the banner; dpo reads the same messages in the clear. The last message is plain text: hidden whole."
echo "    3. $link/c/atelier/t/masked.paiements?tab=masking: the rules that apply to the topic, and whether the account is exempted."
echo "  Not shown here: the expiry at 24 h (tests with a simulated clock), the approval of a SCRAM account (the recipe of the bench) and Avro or Protobuf masking (they need a Schema Registry)"
echo "  Ctrl-C stops the demo."
wait $server
