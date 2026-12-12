#!/usr/bin/env bash
# Starts the demo of recette/demo-v10.yaml: four simulated clusters, a scripted
# endpoint for the assistant and one note of the organization, to judge the axis
# of time and the cursor of the reset, the thresholds drawn on the curves, the
# export of an image, a note cited by the assistant, the projection of the full
# disks, the ceilings of CPU and network of a rebalance, the move of partitions
# of two topics, the filtered lists and their export. It needs neither Kafka nor
# Docker, nor the key of OpenRouter, nor an account (auth.mode is none: everybody
# is an operator). The histories of the disks and of the topic of 1,200 partitions
# are written first by web/e2e/seed (go run), then the clusters replay their first
# hours or minutes at a high speed of the clock, so the script waits for the replay,
# prepares a group and a note, prints the facts behind each link as the API says
# them, then the links. Nothing is written to a Kafka: the previews of the actions
# are plans, run nowhere until a person confirms, and the simulator has nothing
# behind it. KONCIERGE_BIN is the binary to run (bin/koncierge by default). The
# server and the scripted endpoint (web/e2e/fake-llm.mjs, port 18097) stop with
# this script. Run it from WSL after make build.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
bin=${KONCIERGE_BIN:-bin/koncierge}
base=http://127.0.0.1:8099
api=$base/api/v1/clusters
llm_port=18097
for tool in curl jq node go; do
	command -v "$tool" > /dev/null || { echo "$tool is required" >&2; exit 1; }
done
# Never read another server's answers as the demo's.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base already answers: stop that server first" >&2
	exit 1
fi
if curl -s -o /dev/null "http://127.0.0.1:$llm_port/"; then
	echo "port $llm_port is already taken: the scripted endpoint of the assistant needs it" >&2
	exit 1
fi
data=/tmp/koncierge-demo-v10
log=/tmp/koncierge-demo-v10.log
# A replay only writes into an empty history.
rm -rf "$data"
# Three days of readings of the disks that fill (cluster saturation) and a day of
# readings of the topic of 1,200 partitions (cluster timeline), before the server starts.
echo "writing the series of the disks and of the topic of 1,200 partitions..."
go run ./web/e2e/seed -data "$data" -cluster saturation -timeline timeline

pids=()
stop() { kill "${pids[@]}" 2> /dev/null || true; }
trap stop EXIT INT TERM
FAKE_LLM_PORT=$llm_port node web/e2e/fake-llm.mjs > /tmp/koncierge-demo-v10-llm.log 2>&1 &
pids+=($!)
"$bin" serve -config recette/demo-v10.yaml > "$log" 2>&1 &
server=$!
pids+=($server)
alive() { kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }; }
for _ in $(seq 1 60); do
	alive
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done

get() { curl -s "$api/$1"; }
now() { date +%s%3N; }
# The calls that write go with the header that the server asks of a page.
post() { curl -s -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d "$2" "$1"; }
plan() { post "$api/$1/actions/plan" "$2"; } # cluster body: a preview, nothing is run

# The replay of retard has caught up when the axis of its topic holds six hours of
# readings and ends now, as the clock of the cluster tells it.
retard_caught_up() {
	get 'retard/topics/clickstream/timeline?range=6h' | jq -e --argjson now "$(now)" \
		'(.at > $now - 120000) and (.data_from < .from + 900000)' > /dev/null 2>&1
}
# That of seuils, when the agent of broker 1 was read less than two minutes ago,
# and when its two thresholds that hold have become problems.
seuils_caught_up() {
	local at
	at=$(get seuils/agents | jq -r '[.brokers.items[]? | select(.name == "1") | .ok_at] | first // 0')
	[ "${at:-0}" -gt $(($(now) - 120000)) ] \
		&& [ "$(get seuils/issues | jq '[.items[] | select(.kind == "rule_crossed")] | length')" -ge 2 ]
}
echo "replaying the first hours and minutes of the clusters (about 30 seconds)..."
replayed=
for _ in $(seq 1 240); do
	alive
	if retard_caught_up && seuils_caught_up; then
		replayed=1
		break
	fi
	sleep 1
done
[ -n "$replayed" ] || { echo "the replay did not finish in 4 minutes, see $log" >&2; exit 1; }

# What the demo prepares. A group without members at the positions of clickstream-agg,
# which is late: Kafka only resets the offsets of a group that is empty.
align='{"kind":"offsets.align","group":"clickstream-repli","source":"clickstream-agg"}'
post "$api/retard/actions/execute" "$(plan retard "$align" | jq -c --argjson body "$align" '$body + {fingerprint, confirm}')" > /dev/null
# A note of the organization, with a link; the scripted endpoint of the assistant looks
# for its keyword rotaz6c.
note=$(post "$base/api/v1/notes" '{"title":"Rotation d’astreinte","keywords":["astreinte","rotaz6c"],"body":"# Qui appeler\n\nLe **premier niveau** voit les alertes du cluster *seuils* avant tout autre.\n\n- Le [runbook d’astreinte](https://wiki.example.org/astreinte) donne le numéro.\n- Un groupe en retard se repositionne depuis son écran, après un aperçu.\n"}' | jq -r '.id')
[ "$note" != null ] && [ -n "$note" ] || { echo "the note could not be written, see $log" >&2; exit 1; }
asked='Que dit la fiche de rotation ?'
answer=$(post "$base/api/v1/assistant/chat" "$(jq -nc --arg q "$asked" '{messages: [{role: "user", content: $q}], page: "/c/retard", tz: "Europe/Paris", offset: 60, lang: "fr"}')")

points() { # cluster kind key: the points of a curve over the last hour, one a minute
	curl -s -G "$api/$1/series" --data-urlencode "kind=$2" --data-urlencode "key=$3" \
		-d step=60 -d "from=$(($(now) - 3600000))" | jq '.points | length'
}
# A ratio as a percentage.
pct='def pct: (. * 1000 | round) / 10;'
back=$(($(now) - 3 * 3600000))

echo
echo "what the links show:"
get 'retard/topics/clickstream/timeline?range=6h' | jq -r '"  Axis:      retard, clickstream over 6 h: \(.items | length) partitions, a reading every \(.step) s, \(.items[0].produced | map(select(. >= 0)) | length) of \(.items[0].produced | length) steps read on partition 0"'
get 'timeline/topics/wide.events/timeline?range=24h' | jq -r --argjson now "$(now)" '"  Axis:      timeline, wide.events over 24 h: \(.items | length) partitions, a reading every \(.step) s, data from \(($now - .data_from) / 3600000 | floor) h ago"'
get retard/groups/clickstream-agg | jq -r '"  Group:     retard, clickstream-agg is \(.group.state), lag \(.topics[0].lag) messages on \(.topics[0].topic)"'
get retard/groups/clickstream-repli | jq -r '"  Reset:     retard, clickstream-repli is \(.group.state), \(.group.members | length) members, lag \(.topics[0].lag) messages on \(.topics[0].topic)"'
plan retard "$(jq -nc --argjson at "$back" '{kind: "offsets.reset", group: "clickstream-repli", to: "date:\($at)", topics: ["clickstream"]}')" \
	| jq -r '"  Reset:     the preview of a reset to 3 h ago moves \([.changes[] | select(.new != .old)] | length) of \(.changes | length) partitions, \(.blockers | length) blockers, nothing written"'
# A threshold as the curve says it: a ratio in percent, the other metrics in their unit.
value='def v: if .unit == "ratio" then "\(.value * 100) %" else "\(.value) \(.unit)" end;'
get seuils/rules | jq -r "$value"'.items[] | "  Rule:      seuils, \(.name): \(.metric) \(.op) \(v) (\(.severity))\(if .for > 0 then ", for " + (.for / 3600000 | tostring) + " h, so it never holds here" else ", holds now" end)"'
get seuils/issues | jq -r "$value"'.items[] | select(.kind == "rule_crossed") | "  Problem:   seuils, rule_crossed: \(.rule.metric) \(.rule.op) \(.rule | v), now \(.items | map("\(.name) at \(.reading * 1000 | round / 10) %") | join(", "))"'
echo "  Curves:    its broker 4 holds $(points seuils broker_metric '4|process_cpu') points of CPU over the last hour"
curl -s "$base/api/v1/notes/$note" | jq -r '"  Notes:     note \(.id) \"\(.title)\", keywords \(.keywords | join(", "))"'
echo "  Assistant: asked \"$asked\" -> $(echo "$answer" | jq -r '.reply') (steps: $(echo "$answer" | jq -r '[.steps[].tool] | join(", ")'))"
get saturation/saturation | jq -r '.items[] | select(.status == "full_in") | "  Full:      saturation, \(.scope) \(.name)\(if .item then " (" + .item + ")" else "" end) is full in \(.days_left * 10 | round / 10) days"'
get seuils/load | jq -r "$pct"'[.items[] | select(.cpu != null)] | max_by(.cpu.value) | "  Ceiling:   seuils, the most loaded broker is \(.broker) at \(.cpu.value | pct) % of CPU"'
plan seuils '{"kind":"placement.rebalance","cap_cpu":0.4}' | jq -r '"  Ceiling:   the preview of a rebalance with a ceiling of 40 % of CPU leaves out broker \([.after.capped[]?.broker] | map(tostring) | join(", ")) (without a ceiling: none)"'
# A broker that holds a partition of payments and one of orders: one move takes both.
both=$(jq -nc --slurpfile p <(get retard/topics/payments) --slurpfile o <(get retard/topics/orders) '
	([$p[0].partitions[].replicas[]] | unique) as $pb | ([$o[0].partitions[].replicas[]] | unique) as $ob
	| ([$pb[] | select(. as $b | $ob | index($b))] | first) as $b
	| {broker: $b, parts: [{topic: "payments", partitions: [$p[0].partitions[] | select(.replicas | index($b)) | .id]},
	                       {topic: "orders", partitions: [$o[0].partitions[] | select(.replicas | index($b)) | .id]}]}')
others=$(get retard/brokers | jq -c --argjson b "$(echo "$both" | jq .broker)" '[.brokers[].id | select(. != $b)]')
plan retard "$(echo "$both" | jq -c --argjson to "$others" '{kind: "placement.move", from: [.broker], brokers: $to, parts: .parts}')" \
	| jq -r --argjson both "$both" '"  Move:      retard, broker \($both.broker) holds \($both.parts | map("\(.partitions | length) of \(.topic)") | join(" and ")): the preview lists \(.after.moves | length) moves, one job for the two topics"'
get 'retard/topics?readers=none' | jq -r '"  List:      retard, \(.total) topics are read by no group: \([.items[].name] | join(", "))"'
echo "  Export:    the same list, filtered, goes out as CSV from the icon of the bar of the topics"

echo
echo "ready: $base (no account: everybody is an operator, the banner says it)"
echo "  Axis of time and cursor of the reset (criterion 9, about 3 min)"
echo "    24 h of 1,200 partitions  $base/c/timeline/t/wide.events?tab=messages&range=24h (hover, then a click reads the messages at that date)"
echo "    6 h and the group         $base/c/retard/t/clickstream?tab=messages&range=6h&group=clickstream-agg"
echo "    reset to a date           $base/c/retard/g/clickstream-repli (Repositionner, Une date, then 6 h: the date is the cursor, the preview follows)"
echo "  Threshold on a curve (about 2 min)"
echo "    the problems              $base/c/seuils (cpu-hot and fs-90, rule_crossed)"
echo "    broker 4, CPU             $base/c/seuils/b/4?win=1h (solid line at 40 %)"
echo "    host kafka-b              $base/c/seuils/m/kafka-b?win=1h (solid line at 90 % of the file system)"
echo "    group, lag in seconds     $base/c/seuils/g/clickstream-agg?win=1h&view=history (solid line at 600 s)"
echo "  Export of an image (about 1 min)"
echo "    a page with curves        $base/c/seuils/b/4?win=1h (the icon Exporter cette courbe: PNG, SVG, CSV)"
echo "  Note cited by the assistant (about 2 min)"
echo "    the note                  $base/c/retard/org?tab=notes&note=$note"
echo "    the question              open any page, the assistant (scripted endpoint, keyword rotaz6c), ask: $asked"
echo "                              the answer cites the note with its link: click it, the note opens"
echo "  The other functions of the v10 (about 2 min)"
echo "    full in N days, broker    $base/c/saturation/b/5?win=1h"
echo "    full in N days, host      $base/c/saturation/m/kafka-b?win=1h"
echo "    CPU ceiling               $base/c/seuils (Rééquilibrer le cluster, lower the CPU ceiling to 40 % with valeur exacte, then Aperçu: broker 4, at 52 %, is left out)"
echo "    partitions of two topics  $base/c/retard/t/payments (Réassigner, + ajouter un topic, orders, choose partitions, a broker to leave)"
echo "    filtered list             $base/c/retard/org?tab=topics&as=table&readers=none (topics with no reader; then the export icon of the bar)"
wait $server
