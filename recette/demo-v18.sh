#!/usr/bin/env bash
# Starts the demo of recette/demo-v18.yaml: four simulated clusters, to judge by eye what v18 adds. `messages` is the cluster of
# the reading of messages: the script writes about thirty messages of JSON (headers trace-id and source, a nested customer)
# into two topics, `ventes.commandes` and `ventes.paiements`, by the action message.produce, to try the filters on a header and
# on a field, the window « Dernière heure » and the export in CSV and JSON; a masking rule of method hash hides the e-mail of
# the customer for `ops`, and `dpo` is exempted and reads it. `swapped` is the cluster whose id changes 10 s after the start
# (problem cluster_changed, actions refused), `verdicts` the card of the groups with a lag and no reader with the verdict of
# each, `rewind` the group that commits beyond the end of its log. Two local accounts, ops and dpo, with one fixed password,
# demo-v18-pass, printed at the end (simulated data, no real secret). It needs neither Kafka nor Docker.
# KONCIERGE_BIN is the binary to run (built outside the repository, in the working folder, by default), KONCIERGE_HOST the
# address put in the links (localhost by default), KONCIERGE_PORT the port of Koncierge (8118). With KONCIERGE_DEMO_CHECK=1
# the script stops after its checks, with the status of the checks, instead of leaving the server running. The server stops
# with this script (Ctrl-C). The start takes about 2 minutes (the cluster id of `swapped` is seen a cycle after its change, and
# the verdicts need their replay).
set -euo pipefail
cd "$(dirname "$0")/.."
port=${KONCIERGE_PORT:-8118}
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
work=/tmp/koncierge-demo-v18
data=$work/data
log=$work/koncierge.log
rm -rf "$work"
mkdir -p "$data"
pass=demo-v18-pass # simulated data only
server=""
good=0
stop() {
	[ -z "$server" ] || { kill "$server" 2> /dev/null || true; wait "$server" 2> /dev/null || true; }
	# A failure keeps the folder (the log is there); a normal end, or Ctrl-C, removes it.
	if ((good)); then rm -rf "$work"; else echo "kept for the investigation: $work" >&2; fi
}
trap stop EXIT
trap 'good=1; exit 0' INT TERM

# The binary is built outside the repository (the one of bin/ may be the one of a demo that is running).
bin=${KONCIERGE_BIN:-}
if [ -z "$bin" ]; then
	export PATH="$PATH:/usr/local/go/bin"
	command -v go > /dev/null || { echo "go is required (or KONCIERGE_BIN)" >&2; exit 1; }
	bin=$work/koncierge
	echo "building the binary..."
	CGO_ENABLED=0 GOFLAGS=-buildvcs=false go build -trimpath -o "$bin" ./cmd/koncierge
fi

# The key of the masking method hash: 32 bytes at least.
printf '0123456789abcdef0123456789abcdef\n' > "$work/hash.key"
# The file has the default port; another port is put in a copy.
config=$work/koncierge.yaml
sed -e "s/0.0.0.0:8118/0.0.0.0:$port/" recette/demo-v18.yaml > "$config"
export KONCIERGE_PASSWORD=$pass
"$bin" user add ops -role none -cluster messages=operator,swapped=operator,verdicts=reader,rewind=reader -config "$config" > /dev/null
"$bin" user add dpo -role none -cluster messages=operator -config "$config" > /dev/null
unset KONCIERGE_PASSWORD

"$bin" serve -config "$config" > "$log" 2>&1 &
server=$!
for _ in $(seq 1 60); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge does not answer, see $log" >&2; exit 1; }

# One session for each account: the cookie in a file, the token of the writes in another.
signin() { # name
	local body
	body=$(jq -n --arg n "$1" --arg p "$pass" '{name: $n, password: $p}' |
		curl -sf -c "$work/jar-$1" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login") ||
		{ echo "$1 could not sign in, see $log" >&2; exit 1; }
	jq -r '.csrf // empty' <<< "$body" > "$work/csrf-$1"
}
signin ops
signin dpo
get() { curl -sf -b "$work/jar-ops" -H 'X-Requested-With: koncierge' "$api/$1"; }
getdpo() { curl -sf -b "$work/jar-dpo" -H 'X-Requested-With: koncierge' "$api/$1"; }
post() { # cluster path body: the answer of the server whatever its status, the status on the last line
	curl -s -w '\n%{http_code}' -b "$work/jar-ops" -X POST -H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $(cat "$work/csrf-ops")" \
		-H 'Content-Type: application/json' -d "$3" "$api/clusters/$1/$2"
}
act() { # cluster body: the preview, then the execution that the preview asks for
	local plan
	plan=$(post "$1" actions/plan "$2" | sed '$d')
	jq -e '.fingerprint' <<< "$plan" > /dev/null || { echo "the preview of $2 was refused: $plan" >&2; exit 1; }
	local run
	run=$(jq -c --argjson b "$2" '$b + {fingerprint: .fingerprint} + (if .confirm then {confirm: .confirm} else {} end)' <<< "$plan")
	local out
	out=$(post "$1" actions/execute "$run")
	[ "$(tail -n 1 <<< "$out")" = 200 ] || { echo "the action $2 failed: $out" >&2; exit 1; }
}

# The messages: orders, then the payment of each, with the headers of a trace; the e-mails and countries of six customers
# come back, so that the same e-mail gives the same fingerprint. One order in nine (the 5th and the 14th) has no header.
echo "writing the messages (cluster messages)..."
customers=("claire.martin@example.fr FR" "jonas.weber@example.de DE" "lucia.garcia@example.es ES" "marco.rossi@example.it IT" "emma.peeters@example.be BE" "hugo.bernard@example.fr FR")
sources=(checkout mobile backoffice)
methods=(card sepa paypal)
orders=18
payments=14
act messages '{"kind":"topic.create","topic":"ventes.commandes","partitions":1,"replication":3}'
act messages '{"kind":"topic.create","topic":"ventes.paiements","partitions":1,"replication":3}'
n_checkout=0
n_fr=0
for i in $(seq 1 $orders); do
	c=${customers[$(((i * 5) % 6))]}
	email=${c% *}
	country=${c#* }
	source=${sources[$((i % 3))]}
	trace=$(printf '%06x' $((i * 7919 + 305651)))
	amount=$((((i * 3719) % 19000) + 900))
	order=$(printf 'c-%04d' $((1000 + i)))
	value=$(jq -nc --arg o "$order" --arg e "$email" --arg c "$country" --argjson a "$amount" \
		'{orderId: $o, status: "created", customer: {email: $e, country: $c}, amount: ($a / 100), currency: "EUR"}')
	if ((i % 9 == 5)); then headers='{}'; else
		headers=$(jq -nc --arg t "$trace" --arg s "$source" '{"trace-id": $t, source: $s}')
		[ "$source" != checkout ] || n_checkout=$((n_checkout + 1))
	fi
	[ "$country" != FR ] || n_fr=$((n_fr + 1))
	act messages "$(jq -nc --arg k "$order" --arg v "$value" --argjson h "$headers" \
		'{kind: "message.produce", topic: "ventes.commandes", partition: 0, key: $k, value: $v, headers: $h}')"
	if ((i <= payments)); then
		method=${methods[$((i % 3))]}
		value=$(jq -nc --arg p "$(printf 'p-%04d' $((5000 + i)))" --arg o "$order" --arg e "$email" --arg c "$country" --argjson a "$amount" --arg m "$method" \
			'{paymentId: $p, orderId: $o, customer: {email: $e, country: $c}, amount: ($a / 100), method: $m}')
		act messages "$(jq -nc --arg k "$order" --arg v "$value" --arg t "$trace" \
			'{kind: "message.produce", topic: "ventes.paiements", partition: 0, key: $k, value: $v, headers: {"trace-id": $t, source: "psp"}}')"
	fi
done
produced=$((orders + payments))
now=$(date +%s%3N)
hour=$((now - 3600000))
topic=clusters/messages/topics/ventes.commandes
read_q="$topic/messages?partition=0&offset=0&limit=100"

# What each part of the demo must have reached before the links are given. A condition prints its answer, empty while it is not met.
header() { # a filter on a header: the orders with source checkout
	get "$read_q&header=$(jq -rn '"source=checkout" | @uri')" | jq -r --argjson n $n_checkout 'select(.items | length == $n) | select(all(.items[]; .headers | tostring | test("checkout"))) | "\(.items | length) orders, source=checkout"'
}
field() { # a filter on a field: the orders of customers in France
	get "$read_q&field=$(jq -rn '"customer.country=FR" | @uri')" | jq -r --argjson n $n_fr 'select(.items | length == $n) | "\(.items | length) orders, customer.country=FR"'
}
window() { # the last hour: every message, the end of the log reached
	get "$topic/messages?partition=0&from=$hour&limit=100" | jq -r --argjson n $orders 'select(.items | length == $n) | "\(.items | length) messages in the last hour"'
}
export_() { # the export in one request: the whole window, stopped at the end of the log
	get "$topic/messages/export?partition=0&from=$hour" | jq -r --argjson n $orders 'select(.stopped == "end" and (.items | length) == $n) | "export: \(.items | length) messages, stopped: end"'
}
hashed() { # ops reads a fingerprint h:, never an e-mail ; dpo reads the e-mails in the clear, no fingerprint
	local mine theirs
	mine=$(get "$read_q&limit=1" | jq -r '.items[0].value.text') || return 0
	theirs=$(getdpo "$read_q&limit=1" | jq -r '.items[0].value.text') || return 0
	jq -e '.customer.email | test("^h:[0-9a-f]{16}$")' <<< "$mine" > /dev/null &&
		jq -e '.customer.email | test("@example\\.")' <<< "$theirs" > /dev/null && echo "ops reads $(jq -r .customer.email <<< "$mine"), dpo reads $(jq -r .customer.email <<< "$theirs")"
}
previews() { # the previews of two actions on messages, for the call shown under them: a reset of offsets, a SCRAM account
	local a b
	a=$(post messages actions/plan '{"kind":"offsets.reset","group":"analytics","to":"latest"}')
	b=$(post messages actions/plan '{"kind":"scram.upsert","user":"demo-app","password":"demo-only-secret"}')
	[ "$(tail -n 1 <<< "$a")" = 200 ] && [ "$(tail -n 1 <<< "$b")" = 200 ] && echo "previews of offsets.reset and scram.upsert"
}
changed() { # swapped: the cluster that answers for another one, and a preview refused in 409
	get clusters/swapped/issues | jq -e '[.items[]? | select(.kind == "cluster_changed" and .cluster_change.expected != null and .cluster_change.received != null)] | length == 1' > /dev/null || return 0
	local r
	r=$(post swapped actions/plan '{"kind":"topic.create","topic":"refused.by.cluster-changed","partitions":3,"replication":3}')
	[ "$(tail -n 1 <<< "$r")" = 409 ] && [ "$(sed '$d' <<< "$r" | jq -r .code)" = cluster_changed ] && echo "cluster_changed served, the preview refused with 409"
}
verdicts() { # verdicts: the card of the groups without a reader, with the verdict of each
	get clusters/verdicts/issues | jq -r '.items[]? | select(.kind == "stopped_with_lag") | select(.total == 3 and .by_verdict == {stopped: 1, retention: 1, unknown: 1} and all(.items[]; .verdict != null)) |
		"stopped_with_lag: 3 groups, by_verdict \(.by_verdict | tostring)"'
}
beyond() { # rewind: the group that commits beyond the end, in the journal
	local now
	now=$(date +%s%3N)
	get "clusters/rewind/events?from=$((now - 3600000))&to=$now&types=offset_beyond_end,offsets_rewound&limit=50" |
		jq -r '[.items[]? | select((.type == "offset_beyond_end" and .subject == "audit-archivage") or (.type == "offsets_rewound" and .subject == "commandes-notifications"))] | select(length == 2) | "journal: positions put back, position beyond the end"'
}
checks=(header field window export_ hashed previews changed verdicts beyond)
labels=("filter on a header (messages)" "filter on a field (messages)" "window of the last hour (messages)" "export, stopped at the end (messages)"
	"hash of the e-mail for ops, the clear for dpo (messages)" "previews of a reset and of a SCRAM account (messages)"
	"cluster_changed served and a preview refused in 409 (swapped)" "card stopped_with_lag with the verdict of each group (verdicts)" "positions put back and past the end in the journal (rewind)")
done_=()
for _ in "${checks[@]}"; do done_+=(""); done
# The cluster id of `swapped` changes at 10 s and is seen a cycle of topology later, the verdicts wait for their replay: give up
# on a state after 4 minutes and say which.
echo "$produced messages written; waiting for the simulated clusters (about 2 minutes)..."
start=$SECONDS
while ((SECONDS - start < 240)); do
	missing=0
	for i in "${!checks[@]}"; do
		[ -n "${done_[$i]}" ] || done_[i]=$(${checks[$i]} 2> /dev/null || true)
		[ -n "${done_[$i]}" ] || missing=1
	done
	((missing)) || break
	sleep 2
done
failed=0
for i in "${!checks[@]}"; do
	if [ -n "${done_[$i]}" ]; then echo "ok: ${labels[$i]}: ${done_[$i]}"; else echo "FAILED, not reached: ${labels[$i]}" >&2; failed=1; fi
done
((failed == 0)) || { echo "the demo is not what it should be, see $log" >&2; exit 1; }
echo "ready after $((SECONDS - start)) s"

cat <<MSG

Koncierge v18 demo: $link  (accounts ops and dpo, password $pass)
What changed and what to look at:
  1. Messages (cluster « Messages », $produced messages written by the script, $orders orders and $payments payments, headers trace-id and source): $link/c/messages/t/ventes.commandes?tab=messages&partition=0&offset=0 ; try « Header » = source=checkout ($n_checkout orders) and « Champ » = customer.country=FR ($n_fr orders), the block « Dernière heure » of the window, then the export in CSV and JSON (the file says where it stopped). As ops the e-mail of the customer is a fingerprint (h:...), the same e-mail giving the same one; sign in as dpo to read it in the clear.
  2. Cluster changed: $link/c/swapped says « L’adresse répond pour un autre cluster » with the two ids (10 s after the start, then a cycle of reading); $link/c/swapped/org?tab=topics, « Créer un topic », a name, « Voir l’aperçu »: the action is refused and nothing is run.
  3. Groups: $link/c/verdicts has the card « 3 groupes en retard sans lecteur » with the verdict of each (stopped, caught up by the retention, unknown); $link/c/rewind/events says the positions put back outside Koncierge and $link/c/rewind/g/audit-archivage the group committed past the end of its log.
  4. Call shown under a preview: $link/c/messages/g/analytics, « Repositionner », « La fin du log », « Voir l’aperçu », and $link/c/messages/security?tab=users, « Nouveau compte » (SCRAM): open « Appel d’API équivalent » (the password typed is not in it). Do not run them if you want the demo as it is.
Ctrl-C stops the server.
MSG
if [ "${KONCIERGE_DEMO_CHECK:-}" = 1 ]; then
	good=1
	exit 0
fi
wait "$server"
