#!/usr/bin/env bash
# Starts the demo of the v26, « data and comparing assistant » (recette/demo-v26.yaml): four simulated clusters, to judge by eye what
# the v26 adds. Neither Kafka nor Docker, and no key of any model.
#   - `atelier` is open to actions and to the writing of messages (actions.produce), with a simulated Schema Registry. The script
#     prepares it through the API, as `ops`: a topic of JSON orders (300 messages with varied fields, for the table: columns, groups,
#     hidden columns; the 100 of a page by default), a topic of 20 Avro messages decoded by the registry (with a binary field), a
#     topic of messages that no schema decodes (the RAW view), a topic of 30 messages of 300 kB (the stop at 8 MiB), a topic aimed at
#     by masking rules (masked.cartes: RAW greyed with its reason, masked values, `dpo` exempted sees everything), and a topic under
#     a JSON Schema subject (a message that does not conform is refused with the path of its field). The group clickstream-agg of the
#     preset is late: « Lire autour » starts from its positions.
#   - `relais` submits the writing of messages to the agreement of a second operator: two requests are filed by `ops` (one on a topic,
#     one on the masked topic) and wait for `revue`, who reads the content (masked on the masked topic).
#   - `ferme` is open to actions and not to the writing: the block « Produire » is greyed, with its reason.
#   - `demo` replays 15 minutes in 30 seconds, and the panel of the assistant talks to the scripted endpoint of the tests
#     (web/e2e/fake-llm.mjs, started and stopped by this script): it plays `compare` (two to four curves, a period with nothing stored,
#     a cluster that is not known) and `list_brokers` by rack. It does NOT play `families team=` (no scenario for it).
# Accounts are local, created here with one fixed password, demo-v26-pass, printed at the end (simulated data, no real secret): ops,
# revue and dpo, operators of the four clusters (dpo is exempted from the masking).
# The binary is built from this worktree with its web interface rebuilt in a working copy under /tmp (web/dist of the repository is
# versioned and is not touched), so that the demo shows the code as it is.
# KONCIERGE_PORT is the port (8126 by default, never 8100), KONCIERGE_HOST the address put in the links (localhost), KONCIERGE_WORK
# the working folder of the server and KONCIERGE_BUILD the one of the build (both under /tmp/koncierge-demo-v26, both removed at the
# end), KONCIERGE_BIN a binary to run instead of building one. The scripted endpoint takes the port KONCIERGE_PORT + 10000.
# With KONCIERGE_DEMO_CHECK=1 the script proves by the API that each object prepared exists and behaves as announced (the default page
# of 100, the stop `bytes`, `raw_masked`, the columns, the refusal of the JSON Schema, the batch written with its header
# `koncierge-produced`, the request that waits, the content seen by the approver...), says one verdict per line (ok or ÉCHEC), stops
# the server and exits 1 if a line is red. Without it the demo runs until Ctrl-C.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)
port=${KONCIERGE_PORT:-8126}
host=${KONCIERGE_HOST:-localhost}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-v26}
build=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v26-build}
llm_port=$((port + 10000))
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
pw=demo-v26-pass # simulated data only: one easy password for every account
check=${KONCIERGE_DEMO_CHECK:-}
if [ "$port" = 8100 ]; then
	echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2
	exit 1
fi
for dir in "$work" "$build"; do
	case "$dir" in
		/tmp/koncierge-demo-v26*) ;;
		*) echo "$dir : les dossiers de travail doivent être sous /tmp/koncierge-demo-v26 (le script les supprime)" >&2; exit 1 ;;
	esac
done
for tool in curl jq node git tar; do
	command -v "$tool" > /dev/null || { echo "$tool est nécessaire" >&2; exit 1; }
done
# Never read another server's answers as the demo's.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base répond déjà : arrêter ce serveur d'abord (ou régler KONCIERGE_PORT)" >&2
	exit 1
fi
if curl -s -o /dev/null "http://127.0.0.1:$llm_port/"; then
	echo "le port $llm_port est pris : le faux point d'accès de l'assistant en a besoin" >&2
	exit 1
fi

pids=()
jars=
cleanup() {
	trap - EXIT
	[ "${#pids[@]}" -eq 0 ] || kill "${pids[@]}" 2> /dev/null || true
	[ -z "$jars" ] || rm -rf "$jars"
	rm -rf "$work" "$build"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

# --- The binary: built from this worktree, the interface rebuilt in a copy under /tmp ----------------------------------------
bin=${KONCIERGE_BIN:-}
if [ -z "$bin" ]; then
	export PATH="$PATH:/usr/local/go/bin"
	command -v go > /dev/null && command -v npm > /dev/null || { echo "go et npm sont nécessaires (ou KONCIERGE_BIN)" >&2; exit 1; }
	# What the script removes is its own.
	if [ -e "$build" ] && [ -n "$(ls -A "$build" 2> /dev/null)" ] && [ ! -e "$build/.demo-v26-build" ]; then
		echo "$build existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_BUILD" >&2
		trap - EXIT
		exit 1
	fi
	rm -rf "$build"
	mkdir -p "$build/src"
	touch "$build/.demo-v26-build"
	built=$SECONDS
	echo "copie des sources (le web/dist du dépôt n'est pas touché)..."
	git ls-files -z -- go.mod go.sum cmd internal web ':(exclude)web/dist' ':(exclude)web/e2e' | tar --null -T - -cf - | tar -xf - -C "$build/src"
	# The modules of the interface: those of this worktree, else those of the main checkout (same lock file), else the network.
	nm=""
	for d in "$root/web/node_modules" "$(git rev-parse --git-common-dir)/../web/node_modules"; do
		if [ -d "$d" ] && cmp -s "$d/../package-lock.json" "$root/web/package-lock.json"; then nm=$(cd "$d" && pwd); break; fi
	done
	echo "construction de l'interface web..."
	if [ -n "$nm" ]; then
		ln -s "$nm" "$build/src/web/node_modules"
	else
		(cd "$build/src/web" && npm ci --ignore-scripts > "$build/npm.log" 2>&1) || { echo "npm ci a échoué, voir $build/npm.log" >&2; trap - EXIT; exit 1; }
	fi
	(cd "$build/src/web" && nice -n 10 npm run build > "$build/web.log" 2>&1) || { echo "la construction de l'interface a échoué, voir $build/web.log" >&2; trap - EXIT; exit 1; }
	echo "construction du binaire..."
	(cd "$build/src" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false nice -n 10 go build -trimpath -o "$build/koncierge" ./cmd/koncierge) || { echo "la construction du binaire a échoué" >&2; trap - EXIT; exit 1; }
	bin=$build/koncierge
	echo "construit en $((SECONDS - built)) s"
fi

# --- The configuration, the accounts, the scripted endpoint, the server ------------------------------------------------------
rm -rf "$work"
mkdir -p "$work/data"
config=$work/koncierge.yaml
sed -e "s/0.0.0.0:8126/0.0.0.0:$port/" -e "s#/tmp/koncierge-demo-v26#$work#" -e "s#127.0.0.1:18126#127.0.0.1:$llm_port#" recette/demo-v26.yaml > "$config"
users=(ops revue dpo)
clusters=atelier=operator,relais=operator,ferme=operator,demo=operator
for u in "${users[@]}"; do
	KONCIERGE_PASSWORD=$pw "$bin" user add "$u" -role none -cluster "$clusters" -config "$config" > /dev/null
done

FAKE_LLM_PORT=$llm_port node web/e2e/fake-llm.mjs > "$work/llm.log" 2>&1 &
pids+=($!)
"$bin" serve -config "$config" > "$work/koncierge.log" 2>&1 &
server=$!
pids+=($server)
alive() { kill -0 "$server" 2> /dev/null || { echo "koncierge s'est arrêté, voir $work/koncierge.log" >&2; exit 1; }; }
for _ in $(seq 1 60); do
	alive
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge ne répond pas, voir $work/koncierge.log" >&2; exit 1; }

# One cookie jar per account. Calls that write carry the header and the token the server asks of a page.
jars=$(mktemp -d /tmp/koncierge-demo-v26-jars.XXXXXX)
login() {
	jq -n --arg n "$1" --arg p "$pw" '{name: $n, password: $p}' |
		curl -sf -c "$jars/$1" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login" > /dev/null ||
		{ echo "$1 n'a pas pu se connecter, voir $work/koncierge.log" >&2; exit 1; }
	curl -s -b "$jars/$1" "$api/session" | jq -r '.csrf // ""' > "$jars/$1.csrf"
}
get() { curl -s -b "$jars/$1" "$api/$2"; } # account path
# account path body (read from a variable: it may weigh a megabyte, which no command line takes)
post() { printf '%s' "$3" | curl -s -b "$jars/$1" -X POST -H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $(cat "$jars/$1.csrf")" -H 'Content-Type: application/json' --data-binary @- "$api/$2"; }
for u in "${users[@]}"; do login "$u"; done

# An action as an account: its plan, then its execution on the fingerprint (and the token of a message.produce, and the name to type
# again). The answer's HTTP status; the body is left in $jars/last.json. A cluster refreshes behind a creation: the plan is asked
# again until its preview is the one that executes (plan_stale), or until the topic is seen (no fingerprint).
act() { # account cluster body [execute-only fields, a JSON object: the reason of a request]
	local plan fp tok confirm code=000 more=${4:-}
	[ -n "$more" ] || more='{}'
	for _ in $(seq 1 30); do
		plan=$(post "$1" "clusters/$2/actions/plan" "$3")
		fp=$(jq -r '.fingerprint // empty' <<< "$plan")
		if [ -n "$fp" ]; then
			tok=$(jq -r '.execution_token // empty' <<< "$plan")
			confirm=$(jq -r '.confirm // empty' <<< "$plan")
			code=$(jq -c --arg fp "$fp" --arg tok "$tok" --arg confirm "$confirm" --argjson more "$more" \
				'. + $more + {fingerprint: $fp} + (if $tok == "" then {} else {execution_token: $tok} end) + (if $confirm == "" then {} else {confirm: $confirm} end)' <<< "$3" |
				curl -s -o "$jars/last.json" -w '%{http_code}' -b "$jars/$1" -X POST -H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $(cat "$jars/$1.csrf")" -H 'Content-Type: application/json' --data-binary @- "$api/clusters/$2/actions/execute")
			[ "$(jq -r '.code // empty' "$jars/last.json")" = plan_stale ] || { echo "$code"; return; }
		else
			printf '%s' "$plan" > "$jars/last.json"
		fi
		sleep 1
	done
	echo "$code"
}
# An action that must answer the code expected, or the demo stops and says why.
must() { # label expected-code account cluster body [execute-only fields]
	local code
	code=$(act "$3" "$4" "$5" "${6:-}")
	[ "$code" = "$2" ] || { echo "$1 a échoué (HTTP $code, $2 attendu) : $(head -c 600 "$jars/last.json")" >&2; exit 1; }
}
topic() { must "le topic $2 de $1" 200 ops "$1" "$(jq -nc --arg t "$2" --argjson p "${3:-1}" '{kind: "topic.create", topic: $t, partitions: $p, replication: 3}')"; }
# The messages that a jq program makes (the variable $i runs from $2 to $3 excluded; the program makes {key, value, headers?}), written
# in gestures of 100 at most, as `ops`. Optional: a schema {subject, latest} of the whole gesture (a JSON object in $5).
produce() { # cluster topic from to program [schema]
	local from=$3 to step body
	while [ "$from" -lt "$4" ]; do
		step=$((from + 100 < $4 ? from + 100 : $4))
		body=$(jq -nc --arg t "$2" --argjson from "$from" --argjson to "$step" --argjson schema "${6:-null}" \
			"{kind: \"message.produce\", topic: \$t, partition: 0, messages: [range(\$from; \$to) as \$i | $5]} + (if \$schema == null then {} else {value_schema: \$schema} end)")
		must "un lot de $2" 200 ops "$1" "$body"
		from=$step
	done
}

# The clusters that start: the topics of the preset are seen, and the replay of `demo` has begun.
echo "attente des clusters..."
for c in atelier relais ferme; do
	n=0
	for _ in $(seq 1 60); do
		n=$(get ops "clusters/$c/topics" | jq -r '[.items[]? | select(.name == "clickstream")] | length' 2> /dev/null || echo 0)
		[ "${n:-0}" -ge 1 ] && break
		alive
		sleep 1
	done
	[ "${n:-0}" -ge 1 ] || { echo "le cluster $c n'a pas démarré : $(get ops "clusters/$c/topics" | head -c 300)" >&2; exit 1; }
done

# --- Atelier: what the reading shows ----------------------------------------------------------------------------------------
echo "préparation de atelier, en tant qu'ops..."
# 300 orders of varied fields: nested groups (montant, client, livraison, paiement), fields that some messages lack (client.pays,
# client.email, livraison for the shop channel, remise, coupon), an array (articles).
topic atelier commandes.json
produce atelier commandes.json 0 300 '
	(["NOUVELLE", "PAYEE", "EXPEDIEE", "LIVREE"][$i % 4]) as $statut
	| (["web", "mobile", "magasin"][$i % 3]) as $canal
	| (50 + ($i * 37 % 900)) as $ht
	| (["Camille Moreau", "Hugo Lambert", "Inès Fabre", "Louis Girard", "Zoé Bernard", "Noah Rolland", "Jade Perrin", "Léo Marchand"][$i % 8]) as $nom
	| {
		id: "CMD-\(10000 + $i)",
		statut: $statut,
		canal: $canal,
		horodatage: "2026-11-\(10 + $i % 11)T\(8 + $i % 12):\(10 + $i % 50):00Z",
		montant: {ht: $ht, ttc: (($ht * 1.2 * 100 | round) / 100), devise: "EUR"},
		client: ({id: "C\(1000 + $i * 7 % 400)", nom: $nom}
			+ (if $i % 11 == 0 then {} else {pays: ["FR", "DE", "BE", "ES", "IT"][$i % 5]} end)
			+ (if $i % 3 == 0 then {} else {email: "client\($i)@example.org"} end)),
		paiement: ({moyen: ["carte", "virement", "paypal"][$i % 3]}
			+ (if $i % 3 == 0 then {carte: {reseau: ["visa", "mastercard"][$i % 2], derniers: "\(1000 + $i * 13 % 9000)"}} else {} end)),
		articles: [range(0; 1 + $i % 4) | {sku: "SKU-\(100 + . * 7 + $i % 13)", quantite: 1 + . % 3}]
	}
	+ (if $canal == "magasin" then {} else {livraison: {ville: ["Lyon", "Lille", "Nantes", "Rennes", "Bordeaux", "Metz"][$i % 6], mode: ["standard", "express", "relais"][$i % 3], delai_j: 1 + $i % 5}} end)
	+ (if $i % 5 == 0 then {remise: (($i % 4 + 1) * 5)} else {} end)
	+ (if $i % 7 == 0 then {coupon: "NOEL\(20 + $i % 4)"} else {} end)
	| {key: .id, value: tojson, headers: {"trace-id": "t-\(10000 + $i)"}}'
# Two objects of 25 fields: 50 columns, past the 40 where every group of the table starts folded.
topic atelier catalogue.large
produce atelier catalogue.large 0 3 '
	{a: ([range(1; 26) | {key: "x\(. | tostring | if length < 2 then "0" + . else . end)", value: (. + $i)}] | from_entries),
	 b: ([range(1; 26) | {key: "y\(. | tostring | if length < 2 then "0" + . else . end)", value: (. * 2)}] | from_entries)} | {key: "ref-\($i)", value: tojson}'

# An Avro schema with a field of bytes, registered, and 20 messages that it encodes (the registry decodes them on reading; the RAW
# view shows the bytes: the byte 0, the identifier of the schema, then the record).
avro='{"type":"record","name":"Mesure","namespace":"demo","fields":[
 {"name":"capteur","type":"string"},
 {"name":"horodatage","type":{"type":"long","logicalType":"timestamp-millis"}},
 {"name":"valeur","type":"double"},
 {"name":"signature","type":"bytes"}]}'
must "le schéma mesures-avro-value" 200 ops atelier "$(jq -nc --arg s "$avro" '{kind: "schema.register", subject: "mesures-avro-value", schema_type: "AVRO", schema: $s}')"
topic atelier mesures-avro
# The signature is base64 in the JSON that the schema encodes (the bytes: ff fe 00 80 81 c3, 80..84, 00..05, ff ed ec eb ea e9).
produce atelier mesures-avro 0 20 '
	{key: "sonde-\($i % 4)", value: ({capteur: "sonde-\($i % 4)", horodatage: "2026-11-21T0\(6 + $i % 4):\(10 + $i * 2):00.000Z", valeur: (200 + $i * 7 % 90) / 10,
		signature: ["//4AgIHD", "gIGCg4Q=", "AAECAwQF", "/+3s6+rp"][$i % 4]} | tojson)}' '{"subject":"mesures-avro-value","latest":true}'

# Messages that no schema decodes: the wire format of the registry (the byte 0, the identifier 99, which no registry has), then
# control characters. Read as they are, they are shown in hexadecimal; the RAW view names the header of the registry.
topic atelier capteurs.binaire
produce atelier capteurs.binaire 0 6 '
	{key: "sonde-\($i)", value: "\u0000\u0000\u0000\u0000c\u0001\u0002\u0003\u0004\u001b\u007f\(["alpha", "bravo", "charlie", "delta", "echo", "foxtrot"][$i])\u0000\u0010\u001f\u0007"}'

# 30 messages of 300 kB (a JSON with a long text, written by gestures of three, which hold 1 MiB at most): a page stops at 8 MiB,
# after 27 of them, whatever the cap of the page, and says so.
topic atelier exports.gros
for g in $(seq 0 9); do
	head -c 225000 /dev/urandom | base64 -w0 > "$work/blob.txt" # a command line takes 128 kB an argument at most: jq reads it from a file
	body=$(jq -nc --rawfile p "$work/blob.txt" --argjson g "$g" '{kind: "message.produce", topic: "exports.gros", partition: 0,
		messages: [range(0; 3) as $j | {key: "export-\($g * 3 + $j)", value: ({id: "export-\($g * 3 + $j)", type: "export-annuel", payload: $p} | tojson)}]}')
	must "un lot de exports.gros" 200 ops atelier "$body"
done

# The topic aimed at by the masking rules: customers with a card number, an e-mail, a name, a key and two headers.
topic atelier masked.cartes
produce atelier masked.cartes 0 12 '
	{key: "auth-\(["7f3c9e21", "2b90d417", "c04e55a8", "8d17e6b3"][$i % 4])-\($i)",
	 value: ({payment_id: "p-\(1000 + $i)", amount: (20 + $i * 13.5), currency: "EUR",
		card: {pan: ["4242424242424242", "4111111111111881", "5500005555555559", "378282246310005"][$i % 4], expiry: "11/28"},
		customer: {name: ["Jane Doe", "Marie Smith", "Lucas Martin", "Anne-Sophie Dupont"][$i % 4], email: ["jane.doe", "m.smith", "lucas.martin", "a.dupont"][$i % 4] + "@example.org"},
		merchant: {id: "m-1042"}} | tojson),
	 headers: {"x-api-token": "tok_live_\(9000 + $i * 37)", "x-trace-id": "5e1d-\(1000 + $i)"}}'

# A topic under a JSON Schema subject: an amount that is not negative, a currency among three, nothing else in the object.
js='{"type":"object","required":["id","montant","devise"],"properties":{"id":{"type":"string"},"montant":{"type":"number","minimum":0},"devise":{"type":"string","enum":["EUR","CHF","USD"]}},"additionalProperties":false}'
must "le schéma factures-json-value" 200 ops atelier "$(jq -nc --arg s "$js" '{kind: "schema.register", subject: "factures-json-value", schema_type: "JSON", schema: $s}')"
topic atelier factures-json
produce atelier factures-json 0 5 '{key: "f-\($i)", value: ({id: "f-\($i)", montant: (10 + $i * 12.5), devise: ["EUR", "CHF", "USD"][$i % 3]} | tojson)}' '{"subject":"factures-json-value","latest":true}'

# --- Relais: the requests that wait ------------------------------------------------------------------------------------------
echo "préparation de relais : deux demandes d'écriture déposées par ops..."
topic relais commandes.relais
topic relais masked.cartes
reason='{"reason":"Rejeu de trois commandes de la nuit après l’incident"}'
batch=$(jq -nc '{kind: "message.produce", topic: "commandes.relais", partition: 0, messages: [
	{key: "CMD-20001", value: "{\"id\":\"CMD-20001\",\"statut\":\"NOUVELLE\",\"montant\":{\"ttc\":84.9}}", headers: {"trace-id": "t-20001"}},
	{key: "CMD-20002", value: "{\"id\":\"CMD-20002\",\"statut\":\"PAYEE\",\"montant\":{\"ttc\":19.5}}", headers: {"trace-id": "t-20002"}},
	{key: "CMD-20003", value: "{\"id\":\"CMD-20003\",\"statut\":\"NOUVELLE\",\"montant\":{\"ttc\":240}}", headers: {"trace-id": "t-20003"}}]}')
must "la demande du lot de commandes.relais" 202 ops relais "$batch" "$reason"
masked=$(jq -nc '{kind: "message.produce", topic: "masked.cartes", partition: 0, messages: [
	{key: "auth-55aa91c3", value: "{\"payment_id\":\"p-9001\",\"amount\":42.5,\"currency\":\"EUR\",\"card\":{\"pan\":\"4929123412341234\",\"expiry\":\"09/29\"},\"customer\":{\"name\":\"Paul Durand\",\"email\":\"paul.durand@example.org\"},\"merchant\":{\"id\":\"m-1042\"}}", headers: {"x-api-token": "tok_live_77aa88bb99cc", "x-trace-id": "9d3f-0042"}}]}')
must "la demande du message de masked.cartes" 202 ops relais "$masked" '{"reason":"Correction d’un paiement refusé à tort"}'

# --- What the links show, read back as the API gives it (and the objects the message names, found by the API) -----------------
approvals=$(get revue clusters/relais/approvals)
req_plain=$(jq -r '[.items[] | select(.state == "pending" and .target == "commandes.relais")][0].id // empty' <<< "$approvals")
req_masked=$(jq -r '[.items[] | select(.state == "pending" and .target == "masked.cartes")][0].id // empty' <<< "$approvals")
# The group that is late, and the partition where it is the furthest behind (the one « Lire autour » starts from).
grp=$(get ops clusters/atelier/groups/clickstream-agg)
lag_part=$(jq -r '[.positions[] | select(.topic == "clickstream")] | max_by(.lag) | .partition' <<< "$grp")
lag_commit=$(jq -r '[.positions[] | select(.topic == "clickstream")] | max_by(.lag) | .commit' <<< "$grp")
lag_total=$(jq -r '.summary.lag' <<< "$grp")
# What the preview says of a message that does not conform: the path of the field.
bad='{"kind":"message.produce","topic":"factures-json","partition":0,"value_schema":{"subject":"factures-json-value","latest":true},"messages":[{"key":"f-9","value":"{\"id\":\"f-9\",\"montant\":-3,\"devise\":\"EUR\"}"}]}'
refused=$(post ops clusters/atelier/actions/plan "$bad" | jq -r '[.blockers[]? | select(.code == "encode_failed") | .detail][0] // empty')

# --- The checks (KONCIERGE_DEMO_CHECK=1) ------------------------------------------------------------------------------------
checked=0 red=0
verdict() { # ok|red label detail
	checked=$((checked + 1))
	if [ "$1" = ok ]; then
		echo "ok : $2 : $3"
	else
		echo "ÉCHEC : $2 : $3" >&2
		red=$((red + 1))
	fi
}
# A check: the jq filter must say true on the answer; the detail is what the filter prints on the second line of its output.
expect() { # label json filter [detail filter]
	local r
	r=$(jq -r "($3) as \$ok | (if \$ok then \"ok\" else \"red\" end), (try (${4:-\"\"}) catch \"détail illisible\")" <<< "$2" 2> /dev/null || printf 'red\nréponse illisible')
	verdict "$(head -n 1 <<< "$r")" "$1" "$(tail -n +2 <<< "$r" | tr '\n' ' ')"
}
run_checks() {
	local r p raw_m raw_d
	# (1) the reading of the JSON topic: 100 by default, 300 in all, columns drawn from the decoded tree.
	r=$(get ops "clusters/atelier/topics/commandes.json/messages?partition=0&offset=0")
	expect "(1) lecture : la page est de 100 par défaut" "$r" '(.items | length) == 100 and .stopped == "limit" and .next == 100' '"\(.items | length) messages, stopped \(.stopped), next \(.next)"'
	expect "(2) lecture : colonnes du tableau (groupes et champs absents de certains messages)" "$r" \
		'([.columns[].path] as $c | ($c | length) >= 20 and ($c | index("montant.ttc")) != null and ($c | index("client.pays")) != null and ($c | index("livraison.ville")) != null and ($c | index("paiement.carte.reseau")) != null)
		 and ([.columns[] | select(.path == "remise")][0].count < 100) and ([.columns[] | select(.path == "client.email")][0].count < 100) and ([.items[] | select(.cells != null)] | length) == 100' \
		'"\(.columns | length) colonnes, remise sur \([.columns[] | select(.path == "remise")][0].count) messages de 100, client.email sur \([.columns[] | select(.path == "client.email")][0].count)"'
	r=$(get ops "clusters/atelier/topics/commandes.json/messages?partition=0&offset=0&limit=1000")
	expect "(3) lecture : 300 messages au plafond de 1 000, jusqu'à la fin du log" "$r" '(.items | length) == 300 and .stopped == "end"' '"\(.items | length) messages, stopped \(.stopped)"'
	expect "(4) production : le lot écrit porte l'en-tête koncierge-produced (un numéro d'audit par lot)" "$r" \
		'([.items[].headers["koncierge-produced"]] | all(test("^act-[0-9]+$"))) and ([.items[].headers["koncierge-produced"]] | unique | length) == 3' \
		'"\([.items[].headers["koncierge-produced"]] | unique | join(", "))"'
	r=$(get ops "clusters/atelier/topics/catalogue.large/messages?partition=0&offset=0")
	expect "(5) lecture : un tableau de plus de 40 colonnes (groupes repliés au départ)" "$r" '(.columns | length) == 50 and .columns_cut == null' '"\(.columns | length) colonnes"'
	# (6) the Avro topic: decoded by the registry, and RAW.
	r=$(get ops "clusters/atelier/topics/mesures-avro/messages?partition=0&offset=0")
	expect "(6) Avro : décodé par le registre (schéma AVRO), RAW présent" "$r" \
		'(.items | length) == 20 and ([.items[].value.schema.type] | all(. == "AVRO")) and (.items[0].value.text | fromjson | .capteur) == "sonde-0" and (.items[0].raw.value.size > 20)' \
		'"20 messages, \(.items[0].value.schema.subject) v\(.items[0].value.schema.version), premier : \(.items[0].value.text | fromjson | tostring), \(.items[0].raw.value.size) octets bruts"'
	# (7) the binary topic: not decoded, shown in hexadecimal, RAW with the bytes.
	r=$(get ops "clusters/atelier/topics/capteurs.binaire/messages?partition=0&offset=0")
	expect "(7) binaire : valeur en hexadécimal (identifiant 99 inconnu), RAW avec les octets" "$r" \
		'(.items | length) == 6 and ([.items[].value.format] | all(. == "binary")) and (.items[0].value.undecoded != null) and (.items[0].raw.value.base64 | length) > 0' \
		'"6 messages, format \(.items[0].value.format), undecoded : \(.items[0].value.undecoded)"'
	# (8) the stop at 8 MiB.
	r=$(get ops "clusters/atelier/topics/exports.gros/messages?partition=0&offset=0&limit=1000")
	expect "(8) plafond : la page s'arrête à 8 Mio (stopped bytes), avant les 30 messages, malgré le plafond de 1 000" "$r" \
		'.stopped == "bytes" and (.items | length) > 20 and (.items | length) < 30 and .next == (.items | length)' '"\(.items | length) messages lus sur 30, stopped \(.stopped), next \(.next)"'
	r=$(get ops "clusters/atelier/topics/exports.gros/messages?partition=0&offset=$(jq -r .next <<< "$r")&limit=1000")
	expect "(9) plafond : la page suivante reprend où l'arrêt a eu lieu et va jusqu'à la fin" "$r" '.stopped == "end" and (.items | length) > 0 and (.items | length) < 10' '"\(.items | length) messages, stopped \(.stopped)"'
	# (10) the masked topic: as ops (RAW greyed, values masked), as dpo (exempted, everything).
	raw_m=$(get ops "clusters/atelier/topics/masked.cartes/messages?partition=0&offset=0")
	expect "(10) masquage, ops : RAW refusé (raw_masked), aucun message n'a de raw" "$raw_m" '.raw_masked == true and ([.items[] | select(.raw != null)] | length) == 0 and (.items | length) == 12' '"raw_masked \(.raw_masked), \(.items | length) messages"'
	expect "(11) masquage, ops : les champs visés sont masqués (carte, e-mail, nom, clé, en-tête), le reste se lit" "$raw_m" \
		'(.items[0].value.text | fromjson) as $v | ($v.card.pan | test("^[*]*[0-9]{4}$") or test("^[^0-9]*[0-9]{4}$")) and ($v.card.pan != "4242424242424242") and ($v.customer.email != "jane.doe@example.org") and $v.currency == "EUR"
		 and (.items[0].key.text != "auth-7f3c9e21-0") and (.items[0].headers["x-api-token"] | test("tok_live") | not) and (.items[0].masked | length) >= 4' \
		'(.items[0].value.text | fromjson) as $v | "pan \($v.card.pan), e-mail \($v.customer.email), nom \($v.customer.name), clé \(.items[0].key.text), jeton \(.items[0].headers["x-api-token"]), \(.items[0].masked | length) champs masqués"'
	expect "(12) masquage, ops : le tableau porte les valeurs masquées, pas le clair" "$raw_m" \
		'(.columns | map(.path) | index("card.pan")) != null and ([.items[].cells["card.pan"].text] | all(. != null and (test("^4242|^4111|^5500|^3782") | not))) and ([.items[].cells["customer.email"].text] | all(test("jane.doe|m.smith|lucas.martin|a.dupont") | not))' \
		'"colonnes : \([.columns[].path] | join(", ")), première carte du tableau : \(.items[0].cells["card.pan"].text)"'
	raw_d=$(get dpo "clusters/atelier/topics/masked.cartes/messages?partition=0&offset=0")
	expect "(13) masquage, dpo (exempté) : RAW présent, valeurs en clair" "$raw_d" \
		'.raw_masked == null and ([.items[] | select(.raw != null)] | length) == 12 and (.items[0].value.text | fromjson | .card.pan) == "4242424242424242" and .items[0].headers["x-api-token"] == "tok_live_9000"' \
		'"pan \(.items[0].value.text | fromjson | .card.pan), jeton \(.items[0].headers["x-api-token"])"'
	# (14) the group that is late: its positions, and « Lire autour » from them.
	expect "(14) groupe en retard : clickstream-agg a du retard sur une partition de clickstream" "$grp" \
		'.summary.lag > 0 and ([.positions[] | select(.topic == "clickstream" and .lag > 0)] | length) > 0' '"retard \(.summary.lag) messages, partition \(env.LAG_P) à l’offset \(env.LAG_C)"'
	r=$(get ops "clusters/atelier/topics/clickstream/messages?partition=$lag_part&around=$lag_commit")
	expect "(15) Lire autour : 10 messages avant la position du groupe, la position, 40 après (fin de fenêtre : until)" "$r" \
		'(.items | length) >= 40 and .stopped == "until" and ([.items[].offset] | index(env.LAG_C | tonumber)) != null and .items[0].offset == ((env.LAG_C | tonumber) - 10)' '"\(.items | length) messages, de l’offset \(.items[0].offset) à \(.items[-1].offset), stopped \(.stopped)"'
	# (16) the JSON Schema: a message that does not conform is refused with the path of its field, a conforming batch is written.
	p=$(post ops clusters/atelier/actions/plan "$bad")
	expect "(16) JSON Schema : le message non conforme est refusé, avec le chemin du champ (aperçu : encode_failed)" "$p" \
		'([.blockers[] | select(.code == "encode_failed" and (.detail | test("montant"))) | .index] | length) == 1 and .after.messages[0].conformity == "refused"' '"\(.blockers[0].code), message \(.blockers[0].index) : \(.blockers[0].detail)"'
	r=$(get ops "clusters/atelier/topics/factures-json/messages?partition=0&offset=0")
	expect "(17) JSON Schema : les 5 messages conformes sont écrits et lus décodés (JSON Schema)" "$r" '(.items | length) == 5 and ([.items[].value.schema.type] | all(. == "JSON"))' '"\(.items | length) messages, sujet \(.items[0].value.schema.subject)"'
	# (18) the request that waits, and what the approver reads.
	expect "(18) approbation : deux demandes d'écriture attendent, déposées par ops, que revue peut décider" "$approvals" \
		'(.counts.pending == 2) and ([.items[] | select(.state == "pending" and .kind == "message.produce" and .author == "ops" and .can_decide == true)] | length) == 2' '"\(.counts.pending) en attente : \([.items[] | select(.state == "pending") | "#\(.id) \(.target) par \(.author)"] | join(", "))"'
	r=$(get ops clusters/relais/approvals)
	expect "(19) approbation : ops, l'auteur, ne peut pas décider ses propres demandes" "$r" '([.items[] | select(.state == "pending" and .can_decide == true)] | length) == 0' '"can_decide faux pour ses \(.counts.pending) demandes"'
	p=$(get revue "clusters/relais/approvals/$req_plain")
	expect "(20) approbation : l'approbateur lit le contenu du lot (clés, valeurs, en-têtes)" "$p" \
		'([.preview_now.after.messages[].content.key.text] == ["CMD-20001", "CMD-20002", "CMD-20003"]) and (.preview_now.after.messages[0].content.value.text | test("NOUVELLE")) and (.preview_now.after.messages[0].content.headers["trace-id"] == "t-20001")' \
		'"clés \([.preview_now.after.messages[].content.key.text] | join(", "))"'
	p=$(get revue "clusters/relais/approvals/$req_masked")
	expect "(21) approbation : sur le topic masqué, revue lit les valeurs masquées (ni carte, ni e-mail, ni clé, ni jeton en clair)" "$p" \
		'(tostring | test("4929123412341234|paul.durand@example.org|auth-55aa91c3|tok_live_77aa88bb99cc") | not) and ((.preview_now.after.messages[0].content.masked // []) | length) >= 4 and (.preview_now.after.messages[0].content.value.text | test("EUR"))' \
		'"\(.preview_now.after.messages[0].content.masked | length) champs masqués : \([.preview_now.after.messages[0].content.masked[] | .rule] | join(", "))"'
	p=$(get ops "clusters/relais/approvals/$req_masked")
	expect "(22) approbation : l'auteur lit ce qu'il a saisi (rien de masqué)" "$p" '(.preview_now.after.messages[0].content.value.text | test("paul.durand@example.org")) and ((.preview_now.after.messages[0].content.masked // []) | length) == 0' '"e-mail lu en clair par l’auteur"'
	# (23) the cluster that is open to actions and not to the writing.
	p=$(post ops clusters/ferme/actions/plan '{"kind":"message.produce","topic":"orders","partition":0,"key":"k","value":"v"}')
	expect "(23) production fermée : l'aperçu est refusé (produce_actions_disabled) sur ferme, ouvert aux actions" "$p" '.code == "produce_actions_disabled"' '"code \(.code) : \(.error)"'
	r=$(get ops clusters)
	expect "(24) production fermée : la liste des clusters montre ferme ouvert aux actions sans actions_produce" "$r" '([.items[] | select(.id == "ferme")][0] | .actions == true and (.actions_produce // false) == false)' '"ferme : actions \([.items[] | select(.id == "ferme")][0].actions), actions_produce \([.items[] | select(.id == "ferme")][0].actions_produce // "absent")"'
	expect "(25) production ouverte : atelier et relais annoncent actions_produce" "$r" '([.items[] | select(.id == "atelier" or .id == "relais") | .actions_produce] | all(. == true))' '"atelier : \([.items[] | select(.id == "atelier")][0].actions_produce), relais : \([.items[] | select(.id == "relais")][0].actions_produce)"'
	# (26) the assistant: the scripted endpoint plays compare and list_brokers by rack (the replay of `demo` gives its curves a past).
	chat() { # question [jq filter]: the answer of the assistant, asked again (a minute at most) until the filter says true: the replay of demo has not caught up
		local a
		for _ in $(seq 1 20); do
			a=$(post ops assistant/chat "$(jq -nc --arg q "$1" '{messages: [{role: "user", content: $q}], page: "/c/demo", tz: "Europe/Paris", offset: 60, lang: "fr"}')")
			[ -n "${2:-}" ] || break
			jq -e "${2:-.}" <<< "$a" > /dev/null 2>&1 && break
			sleep 3
		done
		echo "$a"
	}
	r=$(chat "Compare les courbes de débit de clickstream et orders" '([.charts[0].series[].points | length] | min) >= 2')
	expect "(26) assistant : « compare » rend une courbe à deux séries, chacune avec ses points" "$r" \
		'([.steps[].tool] == ["compare"]) and .charts[0].type == "line" and (.charts[0].series | length) == 2 and ([.charts[0].series[].points | length] | all(. >= 2))' \
		'"séries \([.charts[0].series[] | "\(.label) (\(.points | length) points\(if .state then ", " + .state else "" end))"] | join(", ")), unité \(.charts[0].unit)"'
	r=$(chat "Compare les quatre courbes" '(.charts // []) | length > 0')
	expect "(27) assistant : quatre séries au plus, chacune avec sa légende" "$r" '.charts[0].type == "line" and (.charts[0].series | length) == 4' '"séries : \([.charts[0].series[].label] | join(" ; "))"'
	r=$(chat "Compare les courbes avec la période d'avant" '(.charts[0].series[0].points | length) >= 2')
	expect "(28) assistant : la série lue une semaine avant, sans donnée gardée, est dite (état missing, aucun point)" "$r" \
		'.charts[0].series[2].state == "missing" and (.charts[0].series[2].points | length) == 0 and (.charts[0].series[0].points | length) > 0' '"états : \([.charts[0].series[] | .state // "ok"] | join(", "))"'
	r=$(chat "Compare les courbes avec un cluster inconnu")
	expect "(29) assistant : un cluster inconnu refuse la comparaison en entier (aucune courbe)" "$r" '([.steps[] | select(.tool == "compare" and .error != null)] | length) == 1 and (.charts // [] | length) == 0' '"\(.steps[0].error)"'
	r=$(chat "Montre le graphique du débit par rack" '([.charts[0].items[].value] | max) > 0')
	expect "(30) assistant : list_brokers par rack rend des barres par rack, débit estimé (≈, pas d'agent)" "$r" \
		'([.steps[].tool] == ["list_brokers"]) and .charts[0].type == "bars" and .charts[0].measure == "racks_rate" and .charts[0].estimated == true and (.charts[0].items | length) >= 2 and ([.charts[0].items[].value] | max) > 0' \
		'"racks : \([.charts[0].items[] | "\(.label) \(.value) msg/s (brokers \(.members | join(","))) "] | join("; "))"'
	echo "contrôles de la v26 : $((checked - red)) ok, $red ÉCHEC sur $checked"
}
export LAG_P=$lag_part LAG_C=$lag_commit
if [ -n "$check" ]; then
	echo "contrôles de la v26 (cluster atelier : topics lus par ops et dpo ; relais : demandes #${req_plain:-?} et #${req_masked:-?}) sur $link"
	run_checks
	[ "$red" -eq 0 ] || exit 1
	exit 0
fi

# --- The message ------------------------------------------------------------------------------------------------------------
m=$link/c/atelier/messages
at='partition=0&offset=0'
cat << MSG

Démo v26 « données et assistant comparatif » : $link  (mot de passe $pw, données simulées)
Comptes : ops (opérateur de atelier, relais, ferme et demo ; a déposé les 2 demandes de relais), revue (mêmes clusters, décide), dpo (mêmes, exempté du masquage : lit tout)
Lecture, sur atelier (environ 10 minutes en tout) :
  1. Tableau, 300 commandes, 100 par page (groupes client.*, montant.*, livraison.*, colonnes à cacher, « Suivants ») : $m?topic=commandes.json&$at&view=table
     plus de 40 colonnes, groupes repliés au départ : $m?topic=catalogue.large&$at&view=table
  2. Avro décodé par le registre, puis RAW : $m?topic=mesures-avro&$at (&view=raw) ; binaire sans schéma (id 99), RAW : $m?topic=capteurs.binaire&$at&view=raw
  3. Plafond de 8 Mio, 30 messages de 300 Ko : la page s'arrête à 27, même à 1 000, puis « Continuer depuis 27 » : $m?topic=exports.gros&$at&limit=1000
  4. Masqué : en ops, RAW grisé avec sa raison et valeurs masquées ; en dpo, tout en clair : $m?topic=masked.cartes&$at&view=table
  5. Lire autour, groupe clickstream-agg (retard $lag_total, partition $lag_part à l'offset $lag_commit) : $m?topic=clickstream&partition=$lag_part&around=$lag_commit&group=clickstream-agg
Production :
  6. Lot sur atelier : saisir 2 ou 3 messages, aperçu, écrire, relire dans Lire (en-tête koncierge-produced) : $m?mode=produce&topic=commandes.json
  7. JSON Schema : topic factures-json, format JSON Schema, sujet factures-json-value, {"id":"f-9","montant":-3,"devise":"EUR"} refusé à l'aperçu (« $refused ») : $m?mode=produce&topic=factures-json
  8. Approbation, en revue : lot de 3 commandes $link/c/relais/approvals?approval=${req_plain:-} ; carte masquée (valeurs masquées pour revue, claires pour ops et dpo) $link/c/relais/approvals?approval=${req_masked:-}
  9. Production fermée, bloc grisé avec sa raison : $link/c/ferme/messages
Assistant, panneau de $link/c/demo (faux point d'accès, sans modèle ; courbes pleines après 30 s de rejeu) : « Compare les courbes de débit de clickstream et orders », « Compare les quatre courbes », « Compare les courbes avec la période d'avant » (série sans donnée, dite), « Compare les courbes avec un cluster inconnu » (refusée en entier), « Montre le graphique du débit par rack »
Non montré : families team= (aucun scénario du faux point d'accès), l'évaluation de l'assistant sur de vrais modèles, un échec partiel réel d'un lot (banc). Ctrl-C arrête le serveur et supprime $work.
MSG
wait "$server"
