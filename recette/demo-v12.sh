#!/usr/bin/env bash
# Starts the demo of recette/demo-v12.yaml: three simulated clusters, to judge by
# eye the three visible things of v12, a version of consolidation. `meta` has, in its
# history written in advance by web/e2e/seed, broker 3 set aside by the collection on two
# captures: its past views say it stale (hatched tile "périmé depuis HH:MM", badge,
# banner, problem broker_mute) where the live view of `meta` says nothing, and a date after
# its return says nothing again. `regle` replays 2 to 7 minutes of the script of demo, then
# runs in real time: the group analytics, stopped, is 1,998 messages behind, which crosses the rule
# alerts.rules "analytics-en-retard" (lag_messages > 1000 for 4m) 4 minutes after the start; it is
# caught up at the 12th minute of the scenario, 5 to 10 minutes after the start: the problem keeps
# its item for the 4 minutes of `for` after that, with the last value that crossed and not the 0
# of the lag now (rules count their time in real time, not during the replay).
# `panne` replays 91 to 96 minutes of showcase2, in which broker 4 stops at the 90th minute for 35: a partition of
# legacy.audit is offline, and the filter health=under_replicated of the list of topics
# keeps it, by inclusion, with the topics that are only under-replicated. It needs
# neither Kafka nor Docker nor an account (auth.mode is none: everybody is an operator).
# The script waits for each fact (about a minute), prints it as the API says it, then the
# links. The history of `meta` is written first by web/e2e/seed (go run): the demo needs go.
# KONCIERGE_BIN is the binary to run (bin/koncierge by default), KONCIERGE_HOST the
# address put in the links (localhost by default). The server stops with this script.
# Run it after make build.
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
data=/tmp/koncierge-demo-v12
log=/tmp/koncierge-demo-v12.log
rm -rf "$data"
# Eighteen minutes of the history of `meta`, ending now, before the server starts.
echo "writing the history of meta..."
go run ./web/e2e/seed -data "$data" -cluster "" -timeline "" -meta meta

"$bin" serve -config recette/demo-v12.yaml > "$log" 2>&1 &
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
hms='def hms: (. / 1000 | floor | strflocaltime("%H:%M:%S"));'

# The rule: its problem is raised 4 minutes after the start, the group is caught up at the
# 12th minute of the scenario, 5 to 10 minutes after the start. What is read is the item once the lag is 0.
lag() { get regle/groups | jq -r '[.items[]? | select(.name == "analytics") | .lag][0] // "none"'; }
caught() { [ "$(lag)" = 0 ] && get regle/issues | jq -e '[.items[]? | select(.kind == "rule_crossed" and (.items | length) > 0)] | length == 1' > /dev/null 2>&1; }
echo "waiting for the group analytics to be caught up while its rule still lists it (5 to 10 minutes)..."
found=
for _ in $(seq 1 1440); do
	alive
	if caught; then
		found=1
		break
	fi
	sleep 0.5
done
[ -n "$found" ] || { echo "the rule analytics-en-retard did not list a group caught up after 12 minutes, see $log" >&2; exit 1; }
fell=$(date +%s%3N)
lagnow=$(lag)
issue=$(get regle/issues | jq -c '[.items[] | select(.kind == "rule_crossed")][0]')

# The offline partition of panne, once its replay is over (about half a minute).
offline() { get "panne/topics?health=offline&limit=1000" | jq -e '(.items | length) >= 1' > /dev/null 2>&1; }
echo "waiting for the replay of panne to end (about half a minute)..."
found=
for _ in $(seq 1 240); do
	alive
	if offline; then
		found=1
		break
	fi
	sleep 1
done
[ -n "$found" ] || { echo "no topic of panne was offline after 4 minutes, see $log" >&2; exit 1; }

# The date of the first capture of the history of `meta`: the exact event that stands 4:55.207 after it.
now=$(date +%s%3N)
t0=$(get "meta/events?from=$((now - 3600000))&to=$((now + 3600000))&types=topic_created&limit=500" | jq -r '[.items[] | select(.subject == "payments.orders.retry") | .ts_hi][0] - (4 * 60000 + 55000 + 207)')
[ -n "$t0" ] && [ "$t0" != null ] || { echo "the history of meta has no capture, see $log" >&2; exit 1; }
step=30000
during=$((t0 + 6 * step + 20000))  # in the silence of broker 3 (03:00 to 04:00 of the history)
inside=$((t0 + 7 * step + 5000))
after=$((t0 + 9 * step))           # after its return

echo
echo "what the links show:"
echo "  Silent broker (meta, broker 3):"
for when in during after; do
	at=${!when}
	label="during the silence"
	[ "$when" = after ] && label="after its return"
	get "meta/brokers?at=$at" | jq -r --arg label "$label" --argjson at "$at" "$hms"'.brokers[] | select(.id == 3) | "    \($label) (\($at | hms)): " + (if .stale_since then "stale_since \(.stale_since | hms), values_at \(.values_at | hms)" else "fresh (no stale_since)" end)'
done
get meta/brokers | jq -r '"    now (live view): \([.brokers[] | select(.stale_since)] | length) stale broker of \(.brokers | length)"'
echo "  Threshold that falls back (regle, rule analytics-en-retard: group.lag_messages > 1000 for 4m):"
echo "$issue" | jq -r --argjson fell "$fell" --arg lagnow "$lagnow" "$hms"'"    lag of analytics at \($fell | hms): \($lagnow) (caught up); the problem rule_crossed (\(.severity)) still lists \(.items | map("\(.name) with the reading \(.reading)") | join(", ")), the last value that crossed and not the lag now; it leaves 4 minutes after the fall of the lag"'
echo "  Filter health of the topics (panne, broker 4 stopped):"
for h in under_replicated under_min_isr offline; do
	get "panne/topics?health=$h&limit=1000" | jq -r --arg h "$h" '"    health=\($h): \(.items | length) of \(.total) topics"'
done
get "panne/topics?health=under_replicated&limit=1000" | jq -r '.items[] | select(.offline > 0 or .under_min_isr > 0) | "    included by inclusion: \(.name), \(.offline) offline partition and \(.under_min_isr) under min ISR, \(.under_replicated) merely under-replicated"'
get "panne/topics?health=under_replicated&limit=1000" | jq -r '"    the other \([.items[] | select(.offline == 0 and .under_min_isr == 0)] | length) topics of the list are merely under-replicated"'

echo
echo "ready: $link (no account: everybody is an operator, the banner says it)"
echo "  The silent broker in a past view (about 2 min)"
echo "    map during the silence    $link/c/meta?at=$during (hatched tile of broker 3 \"périmé depuis HH:MM\", the line under the map, the panel of the problems \"Broker 3 muet\" with \"il ne répond plus depuis ..., ses valeurs datent de ...\")"
echo "    page of broker 3          $link/c/meta/b/3?at=$inside (badge \"périmé depuis HH:MM\", banner \"écarté de la collecte depuis ..., valeurs du ...\" with no age counted to today)"
echo "    map after its return      $link/c/meta?at=$after (no hatched tile, no line under the map, no Broker muet)"
echo "    page after its return     $link/c/meta/b/3?at=$after (no badge, no banner)"
echo "    the same now              $link/c/meta (the live view says nothing: only the history knows the silence)"
echo "  The threshold that falls back (for 4 minutes after the line above: the item leaves 4 minutes after the lag fell)"
echo "    problems of regle         $link/c/regle (the panel of the problems: \"Seuil « analytics-en-retard » franchi par 1 groupe\", analytics with its last crossing reading, not 0)"
echo "    group analytics           $link/c/regle/g/analytics (its lag is 0 there, caught up)"
echo "  The filter health (from 29 to 34 min: the stop of broker 4 lasts 35 minutes of the scenario, the replay having spent some of them)"
echo "    topics under_replicated   $link/c/panne/org?tab=topics&as=table&health=under_replicated (legacy.audit is in the list though only one partition is offline, with the topics under-replicated)"
echo "    topics offline            $link/c/panne/org?tab=topics&as=table&health=offline (legacy.audit alone)"
echo "  Not shown here: the ceiling of the flux of offsets (a real Kafka above 20,000 commits a second), the rereading of the LDAP directory (a directory), the frozen curves of a date of the current slice (a window of a few minutes) and plan_move of several topics and the CSV export (covered by Playwright)"
wait $server
