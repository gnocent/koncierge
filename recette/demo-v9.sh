#!/usr/bin/env bash
# Starts the demo of recette/demo-v9.yaml: two simulated clusters whose agents of
# metrics (jmx_exporter and node_exporter) live in the process, to judge the
# metrics of a broker, those of a host linked to its brokers, an exact rebalance
# of a classic group with the commits of the group, and the degraded state of
# agents that do not answer. Each cluster replays its first minutes at 180 times
# the speed of the clock (the agents are read once a minute: without it a curve
# would take three minutes to have three points), so the script waits for the
# replay, prints the facts behind each link as the API says them, then the links.
# Nothing is written to the clusters and the key of OpenRouter is not read: there
# is no assistant here. KONCIERGE_BIN is the binary to run (bin/koncierge by
# default). The server stops with this script. Run it from WSL after make build.
set -euo pipefail
cd "$(dirname "$0")/.."
bin=${KONCIERGE_BIN:-bin/koncierge}
base=http://127.0.0.1:8099
api=$base/api/v1/clusters
# Never read another server's answers as the demo's.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base already answers: stop that server first" >&2
	exit 1
fi
data=/tmp/koncierge-demo-v9
log=/tmp/koncierge-demo-v9.log
# A replay only writes into an empty history.
rm -rf "$data"
"$bin" serve -config recette/demo-v9.yaml > "$log" 2>&1 &
server=$!
trap 'kill $server 2> /dev/null || true' EXIT INT TERM
for _ in $(seq 1 60); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done

get() { curl -s "$api/$1"; }
now() { date +%s%3N; }
# The replay has caught up with the present when the agent of broker 1 was read less
# than two minutes ago, as the clock of the cluster tells it.
caught_up() { # cluster
	local at
	at=$(get "$1/agents" | jq -r '[.brokers.items[]? | select(.name == "1") | .ok_at] | first // 0')
	[ "${at:-0}" -gt $(($(now) - 120000)) ]
}
echo "replaying the first minutes of the clusters (about 30 seconds)..."
replayed=
for _ in $(seq 1 240); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }
	if caught_up parc && caught_up agents \
		&& [ "$(get 'parc/events?types=group_rebalanced&subject=fraud-scorer' | jq '.items | length')" -ge 2 ]; then
		replayed=1
		break
	fi
	sleep 1
done
[ -n "$replayed" ] || { echo "the replay did not finish in 4 minutes, see $log" >&2; exit 1; }

points() { # cluster kind key: the points of a curve over the last hour, one a minute
	curl -s -G "$api/$1/series" --data-urlencode "kind=$2" --data-urlencode "key=$3" \
		-d step=60 -d "from=$(($(now) - 3600000))" | jq '.points | length'
}
fewest() { sort -n | head -1; }
# What a metric of an agent says: the value, null when the agent did not give it.
round='def r: (. * 1000 | round) / 1000;'

echo
echo "what the links show:"
get parc/brokers/1 | jq -r '"  Broker:    parc, broker 1 runs on \(.machine) (rack \(.rack))"'
get parc/brokers/1/metrics | jq -r '"  Broker:    \(.source) agent\(if .state.controller then ", controller node" else "" end), the agent answers: \(.state.ok), \([.items[] | select(.value != null)] | length) of \(.items | length) metrics have a value (none: \([.items[] | select(.value == null) | .metric] | join(", ")))"'
get parc/brokers/1/metrics | jq -r "$round"'[.items[] | select(.metric | IN("bytes_in", "bytes_out", "messages_in", "request_handler_idle", "produce_p99_ms", "fetch_consumer_p99_ms", "process_cpu", "heap_used_bytes")) | "\(.metric) \(.value | r) \(.unit)"] | "  Broker:    " + join(", ")'
echo "  Broker:    its 8 curves hold at least $(for m in bytes_in bytes_out produce_p99_ms fetch_consumer_p99_ms request_handler_idle request_queue_size process_cpu heap_used_bytes; do points parc broker_metric "1|$m"; done | fewest) points over the last hour"
get parc/hosts/kafka-paris-1/metrics | jq -r '"  Host:      parc, kafka-paris-1 (node_exporter), brokers \(.state.brokers | join(", ")), the agent answers: \(.state.ok)"'
get parc/hosts/kafka-paris-1/metrics | jq -r "$round"'def n($m): [.items[] | select(.metric == $m) | .item] | unique | length;
	"  Host:      cpu busy \([.items[] | select(.metric == "cpu_busy") | .value | r][0]), memory used \([.items[] | select(.metric == "memory_used_ratio") | .value | r][0]), \(n("fs_used_ratio")) file systems, \(n("disk_read_bytes")) disk, \(n("net_receive_bytes")) network card"'
echo "  Host:      its curves hold $(for k in 'cpu_busy|' 'memory_used_ratio|' 'fs_used_ratio|/data/broker-1' 'disk_written_bytes|nvme0n1' 'net_receive_bytes|eth0'; do points parc host_metric "kafka-paris-1|$k"; done | fewest) points at the least over the last hour"
get 'parc/events?types=group_rebalanced&subject=fraud-scorer' | jq -r '.items | reverse[] | "  Rebalance: fraud-scorer at \(.ts_hi / 1000 | floor | localtime | strftime("%H:%M:%S")), generation \(.details.generation) (after \(.details.previous_generation)), \(.details.joined | length) members arrived, \(.details.left | length) left, \(.details.members) now, took at least \(.details.duration_ms / 1000) s"'
get parc/groups/fraud-scorer | jq -r '"  Group:     fraud-scorer is \(.group.state), \(.group.members | length) members, reads \(.topics | map(.topic) | join(", "))"'
get parc/groups/fraud-scorer/commits | jq -r '"  Commits:   fraud-scorer, from \(.source) (\(.stream)), \(.commits_total) commits since the stream began, \(.rate) a minute over \(.partitions_total) partitions, the last at \(.last_commit / 1000 | floor | localtime | strftime("%H:%M:%S"))"'
get agents/agents | jq -r '.brokers.items[] | select(.ok | not) | "  Silent:    agents, the agent of broker \(.name) does not answer: \(.error) (\(.address))"'
get agents/agents | jq -r '.hosts.items[] | select(.ok | not) | "  Silent:    agents, the node_exporter of \(.name) (brokers \(.brokers | join(", "))) does not answer: \(.error)"'
get agents/issues | jq -r '.items[] | select(.kind | IN("agent_silent", "host_agent_silent", "request_threads_saturated", "host_disk_full")) | "  Problem:   agents, \(.kind) (\(.severity)): \(if .kind | IN("agent_silent", "request_threads_saturated") then "broker " else "" end)\(.items | map(.name) | join(", "))"'
get agents/brokers/4/metrics | jq -r '.items[] | select(.metric == "request_handler_idle") | "  Problem:   agents, broker 4 has its request threads idle \(.value * 100 | round)% of the time"'
get agents/brokers/2/metrics | jq -r '.items[] | select(.metric == "process_cpu") | "  Missing:   agents, broker 2 gives no CPU: missing is \(.missing // false)"'

echo
echo "ready: $base"
echo "  Broker:    $base/c/parc/b/1?win=1h"
echo "  Host:      $base/c/parc/m/kafka-paris-1?win=1h"
echo "  Rebalance: $base/c/parc/events?kind=groups&q=fraud-scorer (two lines; Détail names the members)"
echo "  Group:     $base/c/parc/g/fraud-scorer?view=history&win=6h (the curves, then Commits, then Rebalances)"
echo "  Degraded:  $base/c/agents (the problems of the cluster)"
echo "             broker 3, silent       $base/c/agents/b/3?win=1h"
echo "             broker 4, saturated    $base/c/agents/b/4?win=1h"
echo "             kafka-c, silent        $base/c/agents/m/kafka-c?win=1h"
echo "             kafka-b, disk at 92 %  $base/c/agents/m/kafka-b?win=1h"
wait $server
