#!/usr/bin/env bash
# Starts the demo of recette/demo-v14.yaml: three simulated clusters, to judge by eye what v14 adds.
# `streams` is the preset streams: the Kafka Streams applications (orders-enricher, fraud-scoring-stream,
# legacy-billing-sync, and the group of the canary, an anomaly). `atelier` has a simulated Schema Registry and a
# simulated Kafka Connect and is open to actions; the script prepares through the API, as `ops`: an Avro schema with
# logical types (date, timestamp-millis, decimal, uuid) on the subject demo.paiements-value, the topic demo.paiements
# with two messages encoded by that schema, a connector FileStreamSource whose setting connection.password is a secret,
# a subject deleted softly (shown greyed), and a replay of demo.paiements to demo.paiements-copie of `lyon`, waiting
# for the approval of `lyon` (its family messages), which `revue` decides. Accounts are local, created here with one
# fixed password, demo-v14-pass, printed at the end (simulated data, no real secret). It needs neither Kafka nor Docker.
# KONCIERGE_BIN is the binary to run (bin/koncierge by default), KONCIERGE_HOST the address put
# in the links (localhost by default). The server stops with this script.
# Run it after make build.
set -euo pipefail
cd "$(dirname "$0")/.."
bin=${KONCIERGE_BIN:-bin/koncierge}
port=8100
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
data=/tmp/koncierge-demo-v14
log=/tmp/koncierge-demo-v14.log
jars=$(mktemp -d /tmp/koncierge-demo-v14-jars.XXXXXX)
rm -rf "$data"
mkdir -p "$data"

# Three accounts: ops and revue operate the three clusters (revue is the second operator, who approves what ops
# submits); atelier-seul operates atelier only (it can see the request, not decide it, nor replay to lyon).
pass() { echo "demo-v14-pass"; }  # simulated data only: one easy password for every account
declare -A secret=([ops]=$(pass) [revue]=$(pass) [atelier-seul]=$(pass))
add() { KONCIERGE_PASSWORD=${secret[$1]} "$bin" user add "$@" -config recette/demo-v14.yaml > /dev/null; }
add ops -role none -cluster atelier=operator,streams=operator,lyon=operator
add revue -role none -cluster atelier=operator,streams=operator,lyon=operator
add atelier-seul -role none -cluster atelier=operator

"$bin" serve -config recette/demo-v14.yaml > "$log" 2>&1 &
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
# An action that must answer the code expected, or the demo stops and says why.
must() { # label expected-code account cluster body [execute-only fields]
	local code
	code=$(act "$3" "$4" "$5" "${6:-}")
	[ "$code" = "$2" ] || { echo "$1 failed (HTTP $code, $2 expected): $(cat "$jars/last.json")" >&2; exit 1; }
	echo "  $1: HTTP $code"
}
for u in ops revue atelier-seul; do login "$u"; done

# The clusters that start: `streams` has its groups (the screen Streams reads them).
echo "waiting for the clusters..."
n=0
for _ in $(seq 1 60); do
	n=$(get ops clusters/streams/groups | jq -r '[.items[]? | select(.name | test("^(orders-enricher|fraud-scoring-stream|legacy-billing-sync)$"))] | length' 2> /dev/null || echo 0)
	[ "${n:-0}" -ge 3 ] && break
	sleep 1
done
[ "${n:-0}" -ge 3 ] || { echo "the groups of streams did not come up: $(get ops clusters/streams/groups | head -c 300)" >&2; exit 1; }

# The Avro schema with logical types, the topic and two messages that the schema encodes.
echo "preparing atelier as ops..."
schema='{"type":"record","name":"Paiement","namespace":"demo","fields":[
 {"name":"id","type":{"type":"string","logicalType":"uuid"}},
 {"name":"date","type":{"type":"int","logicalType":"date"}},
 {"name":"horodatage","type":{"type":"long","logicalType":"timestamp-millis"}},
 {"name":"montant","type":{"type":"bytes","logicalType":"decimal","precision":12,"scale":2}},
 {"name":"devise","type":"string"}]}'
must "schema demo.paiements-value registered" 200 ops atelier "$(jq -nc --arg s "$schema" '{kind: "schema.register", subject: "demo.paiements-value", schema_type: "AVRO", schema: $s}')"
must "topic demo.paiements created" 200 ops atelier '{"kind":"topic.create","topic":"demo.paiements","partitions":1,"replication":3}'
produce() { # key value
	must "message $1 produced" 200 ops atelier "$(jq -nc --arg k "$1" --arg v "$2" '{kind: "message.produce", topic: "demo.paiements", partition: 0, key: $k, value: $v, value_schema: {subject: "demo.paiements-value", latest: true}}')"
}
produce pay-0001 '{"id":"3f2b8c1e-5a47-4d0e-9b6a-1c2d3e4f5a60","date":"2026-11-13","horodatage":"2026-11-13T09:41:12.250Z","montant":"1249.90","devise":"EUR"}'
produce pay-0002 '{"id":"b7a91d44-0c3e-4f6b-8e25-7d9a0b1c2e33","date":"2026-11-13","horodatage":"2026-11-13T10:02:47.800Z","montant":"87.05","devise":"EUR"}'

# A connector of Kafka Connect with a secret: the screen shows it masked, and an edit never reads it back.
must "connector journal-fichier created" 200 ops atelier "$(jq -nc '{kind: "connector.create", connect: "main", connector: "journal-fichier", plugin: "org.apache.kafka.connect.file.FileStreamSourceConnector",
	settings: {file: "/var/log/paiements.log", topic: "demo.paiements-fichier", "tasks.max": "1", "connection.password": "s3cr3t-demo-14"}}')"

# A subject deleted softly (kept by the registry, shown greyed), then one left alone to delete by hand.
old='{"type":"record","name":"Ancien","namespace":"demo","fields":[{"name":"id","type":"string"}]}'
draft='{"type":"record","name":"Brouillon","namespace":"demo","fields":[{"name":"id","type":"string"}]}'
must "schema demo-anciens-value registered" 200 ops atelier "$(jq -nc --arg s "$old" '{kind: "schema.register", subject: "demo-anciens-value", schema_type: "AVRO", schema: $s}')"
must "schema demo-brouillon-value registered" 200 ops atelier "$(jq -nc --arg s "$draft" '{kind: "schema.register", subject: "demo-brouillon-value", schema_type: "AVRO", schema: $s}')"
must "subject demo-anciens-value deleted softly" 200 ops atelier '{"kind":"schema.delete","subject":"demo-anciens-value","scope":"subject"}'

# The replay between clusters: the target topic of `lyon`, then the replay, which waits (messages is in the
# approval families of lyon, and the request is listed under the source, atelier).
echo "preparing lyon, then the replay..."
must "topic demo.paiements-copie created on lyon" 200 ops lyon '{"kind":"topic.create","topic":"demo.paiements-copie","partitions":1,"replication":3}'
must "replay of demo.paiements to lyon submitted" 202 ops atelier '{"kind":"topic.replay","topic":"demo.paiements","target":"demo.paiements-copie","target_cluster":"lyon"}' '{"reason":"Copie des paiements de la journée vers Lyon pour les essais"}'

# What the demo says it shows, read back as the API gives it.
echo
echo "what the links show:"
get revue clusters/atelier/approvals | jq -r '"  atelier approvals, as revue: \(.counts.pending) request waiting: " + ([.items[] | select(.state == "pending") | "#\(.id) \(.kind) \(.target) by \(.author), can_decide \(.can_decide)"] | join(", "))'
get atelier-seul clusters/atelier/approvals | jq -r '"  atelier approvals, as atelier-seul: " + ([.items[]? | select(.state == "pending") | "#\(.id) can_decide \(.can_decide)"] | join(", "))'
get ops clusters/atelier/schemas | jq -r '"  atelier subjects: " + ([.items[] | select(.subject | startswith("demo")) | "\(.subject) v\(.version)" + (if .deleted then " (deleted softly, greyed)" else "" end)] | join(", "))'
get ops "clusters/atelier/topics/demo.paiements/messages?partition=0&offset=0&limit=2" | jq -r '.items[]? | "  demo.paiements offset \(.offset), key \(.key.text // .key), decoded: \(.value.text // .value | tostring | gsub("[\n ]+"; " ") | .[0:150])"'
get ops clusters/atelier/connect/main/journal-fichier | jq -r '"  connector \(.name): \(.state), connection.password \(.config["connection.password"])"'
get ops clusters/streams/groups | jq -r '"  streams groups: " + ([.items[]? | .name] | map(select(test("^(orders-enricher|fraud|legacy)"))) | join(", "))'

echo
echo "ready: $link (sign in with one of these accounts, simulated data, nothing real)"
echo "  ops          ${secret[ops]}   operator of atelier, streams and lyon, submitted the replay"
echo "  revue        ${secret[revue]}   operator of the same three, decides the replay"
echo "  atelier-seul ${secret[atelier-seul]}   operator of atelier only (sees the request, cannot decide it nor replay to lyon)"
echo "  What to look at (about 10 minutes)"
echo "    1. $link/c/atelier, tab Schemas, as ops: demo.paiements-value (date, timestamp-millis, decimal, uuid), demo-anciens-value greyed (deleted softly); register a new version, then delete demo-brouillon-value (soft, then for good)."
echo "    2. $link/c/atelier, tab Connect: journal-fichier, its connection.password shown masked; edit another setting and save: the secret is kept without ever being read back (the plan shows ********, unchanged)."
echo "    3. $link/c/atelier/t/demo.paiements?tab=messages: the two messages read decoded by the schema; then Produce a third one with the schema demo.paiements-value (latest), and read it back."
echo "    4. $link/c/streams, tab Streams: the applications (orders-enricher certain and lagging, fraud-scoring-stream, legacy-billing-sync stopped, the canary as an anomaly); open orders-enricher: its topology, sub-topologies and internal topics."
echo "    5. $link/c/atelier, tab Approvals, as revue: the replay of demo.paiements to lyon/demo.paiements-copie waits (its preview of now, the warning that schema ids are not translated); approve it (type the name again), then read demo.paiements-copie on lyon. As atelier-seul: the request is listed, but no decision (not an operator of lyon), and lyon is not offered as a target."
echo "  Not shown here: a replay stopped by a target that is down and resumed (the recipe of the bench), the topology of a real application (the bench too)"
echo "  Ctrl-C stops the demo."
wait $server
