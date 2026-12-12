#!/usr/bin/env bash
# Starts the demo of recette/demo-v11.yaml: three simulated clusters, `mute` whose
# broker 7 says nothing to the collection from the fifth second on, `temoin`
# whose brokers all answer, and `meta` whose journal holds the events that the log of
# metadata of the controllers dates, to judge by eye what v11 shows of a silent broker: the
# hatched tile "périmé depuis HH:MM", the line under the map, the problem
# broker_mute, the badge and the banner of the page of the broker, the word "muet"
# in the preview of an action that touches it. It needs neither Kafka nor Docker
# nor an account (auth.mode is none: everybody is an operator). The script waits
# until the API says broker 7 is stale, prints the facts behind each link as the
# API says them, then the links. Nothing is written to a Kafka: the previews of the
# actions are plans, run nowhere until a person confirms, and the simulator has
# nothing behind it. The history of `meta` (eighteen minutes of captures, some events
# dated to the millisecond, a flap of the ISR of 4.1 s, a gap of the log of 2 min 32) is
# written first by web/e2e/seed (go run), with no reader and no controller: the demo
# needs go, and reads the journal of `meta` within the hour. KONCIERGE_BIN is the binary to run (bin/koncierge by default),
# KONCIERGE_HOST the address put in the links (localhost by default). The server
# stops with this script. Run it after make build.
set -euo pipefail
cd "$(dirname "$0")/.."
bin=${KONCIERGE_BIN:-bin/koncierge}
port=8099
host=${KONCIERGE_HOST:-localhost}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1/clusters
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
for tool in curl jq go; do
	command -v "$tool" > /dev/null || { echo "$tool is required" >&2; exit 1; }
done
# Never read another server's answers as the demo's.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base already answers: stop that server first" >&2
	exit 1
fi
data=/tmp/koncierge-demo-v11
log=/tmp/koncierge-demo-v11.log
rm -rf "$data"
# Eighteen minutes of the journal of `meta`, ending now, before the server starts.
echo "writing the journal of meta..."
go run ./web/e2e/seed -data "$data" -cluster "" -timeline "" -meta meta

"$bin" serve -config recette/demo-v11.yaml > "$log" 2>&1 &
server=$!
stop() { kill "$server" 2> /dev/null || true; }
trap stop EXIT INT TERM
alive() { kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }; }
for _ in $(seq 1 60); do
	alive
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done

get() { curl -s "$api/$1"; }
# The calls that write go with the header that the server asks of a page.
post() { curl -s -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d "$2" "$1"; }
plan() { post "$api/$1/actions/plan" "$2"; } # cluster body: a preview, nothing is run

# Broker 7 falls silent at the fifth second, and the collection sees it a cycle later.
stale() { get mute/brokers | jq -e '[.brokers[]? | select(.id == 7 and .stale_since and .values_at)] | length == 1' > /dev/null 2>&1; }
echo "waiting for the collection to set broker 7 aside (about 30 seconds)..."
found=
for _ in $(seq 1 120); do
	alive
	if stale; then
		found=1
		break
	fi
	sleep 1
done
[ -n "$found" ] || { echo "broker 7 was not stale after 2 minutes, see $log" >&2; exit 1; }

hms='def hms: (. / 1000 | floor | strflocaltime("%H:%M:%S"));'
echo
echo "what the links show:"
get mute/brokers | jq -r "$hms"'.brokers[] | select(.id == 7) | "  Broker 7:  mute, stale_since \(.stale_since | hms), values_at \(.values_at | hms) (the figures are older than the silence)"'
get mute/brokers | jq -r '"  Others:    mute, \([.brokers[] | select(.stale_since)] | length) stale broker of \(.brokers | length): \([.brokers[] | select(.stale_since) | .id] | join(", "))"'
get mute/issues | jq -r "$hms"'.items[] | select(.kind == "broker_mute") | "  Problem:   mute, broker_mute (\(.severity)) on broker \(.items | map(.name) | join(", ")): silent since \(.since | hms), its values date from \(.values_at | hms)"'
get mute/issues | jq -r '"  Problems:  mute lists \(.items | length): \([.items[].kind] | join(", "))"'
get temoin/brokers | jq -r '"  Witness:   temoin, \([.brokers[] | select(.stale_since)] | length) stale broker of \(.brokers | length)"'
get temoin/issues | jq -r '"  Witness:   temoin, broker_mute among its \(.items | length) problems (\([.items[].kind] | join(", "))): \(if ([.items[].kind] | index("broker_mute")) then "YES (unexpected)" else "none" end)"'
plan mute '{"kind":"placement.drain","broker":7}' | jq -r '"  Preview:   draining broker 7 of mute: \(.after.moves | length) moves planned, \(.blockers | length) blockers, nothing written (the word \"muet\" comes with the page)"'
# The journal of `meta` as the API says it: an event dated by the log has ts_lo = ts_hi.
echo "  Journal of meta (oldest first; exact = ts_lo equals ts_hi, dated by the log of metadata):"
now=$(date +%s%3N)
get "meta/events?from=0&to=$((now + 3600000))&limit=200" | jq -r '
	def t: (. / 1000 | floor | strflocaltime("%H:%M:%S"));
	def ms: "." + (("000" + ((. % 1000) | tostring))[-3:]);
	def at: t + ms;
	.items | reverse | .[] | "    \(.type) \(.subject): \(if .ts_lo == .ts_hi then "exact at \(.ts_hi | at)" else "between \(.ts_lo | t) and \(.ts_hi | t)" end)\(if .details.returned_after_ms then ", back after \(.details.returned_after_ms) ms" else "" end)"'

echo
echo "ready: $link (no account: everybody is an operator, the banner says it)"
echo "  The silent broker (about 3 min)"
echo "    overview of mute          $link/c/mute (hatched tile of broker 7 \"périmé depuis HH:MM\", its figures kept; the line under the map; the panel of the problems, Broker 7 muet; hover the tile)"
echo "    page of broker 7          $link/c/mute/b/7 (badge, banner \"Ce broker ne répond plus\", hatched figures)"
echo "    preview of an action      $link/c/mute/b/7 (click \"Vider ce broker\": a line \"Broker 7 muet : l'écriture garde ses délais habituels\" and the tag \"muet\"; nothing is run)"
echo "  The same on a cluster that answers (about 1 min)"
echo "    overview of temoin        $link/c/temoin (no hatched tile, no line under the map, no Broker muet in the panel of the problems; its other problems are those of any small cluster)"
echo "    page of broker 7          $link/c/temoin/b/7 (no badge, no banner; \"Vider ce broker\": no mention of \"muet\")"
echo "  The journal of the metadata (about 2 min)"
echo "    journal of meta           $link/c/meta/events?at=$now&win=1h (within the hour; the lines above: exact ones with the hour to the millisecond, the flap of the ISR of payments.orders-3 (4.1 s), the gap of 2 min 32, the topics and the reassignment bounded around it; before / after on the reassignment shows the replica that left)"
echo "  Not shown here: the length \"(depuis 3 h 12)\" of the banner (after an hour of silence), the replay under a LSO that goes back and the dating of the moves (a real Kafka only)"
wait $server
