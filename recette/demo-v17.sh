#!/usr/bin/env bash
# Starts the demo of recette/demo-v17.yaml: five simulated clusters, to judge by eye what v17 adds. `kafka4` is the cluster
# of Kafka 4.x (groups of four types and share groups, the ELR of a topic, the features, certificates near their end), `regles`
# the same one replayed over 15 days for the rules (a relative rule, an hour-before rule, rules on the journal of events, and
# the ACLs changed outside Koncierge), `isole` a broker isolated next to one that is lost, `controleur` and `controleur2` the
# dedicated controllers that do not answer (one of three, then two of three). One local account, ops, with one fixed password,
# demo-v17-pass, printed at the end (simulated data, no real secret). It needs neither Kafka nor Docker, but node: the script
# starts a small receiver that answers 200 to every webhook, so that the journal of events shows who was told (port 8199).
# KONCIERGE_BIN is the binary to run (bin/koncierge by default), KONCIERGE_HOST the address put in the links (localhost by
# default), KONCIERGE_PORT the port of Koncierge (8100), KONCIERGE_HOOK_PORT that of the receiver (8199). The server and the
# receiver stop with this script. Run it after make build; the start takes about 3 minutes (15 days to replay for `regles`,
# then the minute that a notification of events waits to group a burst).
set -euo pipefail
cd "$(dirname "$0")/.."
bin=${KONCIERGE_BIN:-bin/koncierge}
port=${KONCIERGE_PORT:-8100}
hookport=${KONCIERGE_HOOK_PORT:-8199}
host=${KONCIERGE_HOST:-localhost}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
for tool in curl jq node; do
	command -v "$tool" > /dev/null || { echo "$tool is required" >&2; exit 1; }
done
# Never read another server's answers as the demo's.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base already answers: stop that server first" >&2
	exit 1
fi
if curl -s -o /dev/null "http://127.0.0.1:$hookport/"; then
	echo "port $hookport (the receiver of webhooks) is taken: set KONCIERGE_HOOK_PORT" >&2
	exit 1
fi
data=/tmp/koncierge-demo-v17
log=/tmp/koncierge-demo-v17.log
hooklog=/tmp/koncierge-demo-v17-hook.log
jar=$(mktemp /tmp/koncierge-demo-v17-jar.XXXXXX)
rm -rf "$data"
mkdir -p "$data"
pass=demo-v17-pass # simulated data only
# The file has the default ports; another port is put in a copy.
config=$data/koncierge.yaml
sed -e "s/0.0.0.0:8100/0.0.0.0:$port/" -e "s/127.0.0.1:8199/127.0.0.1:$hookport/g" recette/demo-v17.yaml > "$config"
KONCIERGE_PASSWORD=$pass "$bin" user add ops -role none -cluster kafka4=operator,regles=operator,isole=operator,controleur=operator,controleur2=operator -config "$config" > /dev/null

# The receiver of the webhooks: it accepts everything, answers 200 and writes one line for each.
cat > "$data/hook.mjs" <<'JS'
import { createServer } from 'node:http';
createServer((req, res) => {
  let body = '';
  req.on('data', (d) => (body += d));
  req.on('end', () => {
    console.log(new Date().toISOString(), req.method, req.url, body.slice(0, 160).replace(/\n/g, ' '));
    res.writeHead(200);
    res.end('ok');
  });
}).listen(Number(process.argv[2]), '127.0.0.1');
JS
node "$data/hook.mjs" "$hookport" > "$hooklog" 2>&1 &
hook=$!
"$bin" serve -config "$config" > "$log" 2>&1 &
server=$!
stop() { kill "$server" "$hook" 2> /dev/null || true; rm -f "$jar"; }
trap stop EXIT INT TERM
for _ in $(seq 1 60); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }
	kill -0 "$hook" 2> /dev/null || { echo "the receiver of webhooks stopped, see $hooklog" >&2; exit 1; }
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge does not answer, see $log" >&2; exit 1; }
jq -n --arg p "$pass" '{name: "ops", password: $p}' |
	curl -sf -c "$jar" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login" > /dev/null ||
	{ echo "ops could not sign in, see $log" >&2; exit 1; }
get() { curl -sf -b "$jar" -H 'X-Requested-With: koncierge' "$api/$1"; }
day=86400000

# What each cluster must have reached before the links are given. A condition prints its answer, empty while it is not met.
types() { # kafka4: the four types of groups are there, three of them share groups
	get clusters/kafka4/groups?limit=100 | jq -r '.counts.type | select(.classic > 0 and .consumer > 0 and .share == 3 and .streams > 0) | "classic \(.classic), consumer \(.consumer), share \(.share), streams \(.streams)"'
}
shares() { # kafka4: a share group that is healthy, one that is stopped, one whose lag cannot be read
	get 'clusters/kafka4/groups?type=share&limit=100' | jq -r '[.items[] | {key: .name, value: .}] | from_entries |
		select(.["notifications-mail-dispatch"].verdict.name == "healthy" and .["paiements-relances-batch"].verdict.name == "stopped" and
			.["paiements-relances-batch"].members == 0 and .["securite-alertes-triage"].verdict.name == "unknown" and
			.["securite-alertes-triage"].lag_unreadable != null) | "healthy, stopped (no member), lag unreadable"'
}
elr() { # kafka4: the five partitions of prod.paiements.ordres-v2 in the five states of the ELR
	get clusters/kafka4/topics/prod.paiements.ordres-v2 | jq -r '(.partitions | map({key: (.id | tostring), value: .}) | from_entries) as $p |
		select($p["0"].elr == [] and $p["1"].elr == [2] and $p["2"].elr == [2, 3] and $p["3"].elr == [] and $p["3"].last_known_elr == [1] and $p["4"].elr == [3]) | "ok"'
}
features() { # kafka4: the finalized features, the ELR one among them
	get clusters/kafka4/summary | jq -r '.features | select(any(.[]; .name == "eligible.leader.replicas.version" and .level == 1) and any(.[]; .name == "metadata.version" and .level_name == "4.4-IV2")) | "ok"'
}
certs() { # kafka4: the client certificate ends within 7 days, one has expired, eight brokers share their end
	get clusters/kafka4/issues | jq -r --argjson now "$(date +%s%3N)" --argjson day $day '.items[]? | select(.kind == "cert_expiring") |
		select(any(.items[]; .source == "client" and .severe == true and .not_after > $now and .not_after - $now < 7 * $day) and
			any(.items[]; .expired == true) and any(.items[]; .group.count == 8)) | "ok"'
}
fenced() { # isole: one broker isolated, one lost
	get clusters/isole/issues | jq -r '[.items[]? | select((.kind == "broker_fenced" and .subject == "4") or (.kind == "broker_lost" and .subject == "9"))] | select(length == 2) | "ok"'
}
controller_warn() { get clusters/controleur/issues | jq -r '.items[]? | select(.kind == "controller_lost" and .severity == "warn") | "ok"'; }
controller_severe() { get clusters/controleur2/issues | jq -r '.items[]? | select(.kind == "controller_lost" and .severity == "severe") | "ok"'; }
rules() { # regles: every rule replayed (a rule that cannot be says so), chute-production on the falls the simulator plans, and the rules on events
	# The 15 days replay at 12000 times the speed, and a slice of 5 minutes that the collection misses (the machine is busy) is no measure: it
	# cuts a long fall in two episodes, so that the count varies from one start to the next. What does not vary is where the episodes are: the
	# falls of prod.* above the floor that internal/sim/relative.go plans (Kafka4Episodes), in hours from the start of the cluster (from, which
	# is the first slice read, is a few minutes later). Each planned fall must have an episode that starts in it (up to half an hour after its
	# end: a rule is read one slice late), and no episode may start outside them.
	get clusters/regles/rules | jq -r '[.items[]? | {key: .name, value: .replay}] | from_entries |
		(.["chute-production"]) as $c |
		([[30, 30.5], [46, 46.34], [66, 78], [130, 130.67], [250, 250.5], [355, 370]]) as $falls |
		select($c.state == "ok" and
			([$c.episodes[] | (.start - $c.from) / 3600000] as $at |
				all($falls[]; . as $f | any($at[]; . >= $f[0] - 0.25 and . <= $f[1] + 0.5)) and
				all($at[]; . as $a | any($falls[]; $a >= .[0] - 0.25 and $a <= .[1] + 0.5))) and
			.["pic-trafic"].state == "ok" and .["retard-inatteignable"].count == 0 and
			.["creux-web"].state == "ok" and .["reseau-entrant-kafka"].state == "unreplayable" and
			.["topics-prod-recrees"].count == 2 and .["changements-de-droits"].count == 3) |
		"chute-production: the 6 planned falls found, in \($c.count) episodes"'
}
crossed() { # regles: the relative rule is crossed now, on prod.paiements
	get clusters/regles/issues | jq -r '.items[]? | select(.kind == "rule_crossed" and .subject == "chute-production") | "ok"'
}
acls() { # regles: an ACL added outside Koncierge, and told to a channel
	local now
	now=$(date +%s%3N)
	get "clusters/regles/events?from=$((now - 20 * day))&to=$now&types=acl_added,acl_removed&limit=100" |
		jq -r '[.items[]? | select(.type == "acl_added" and .details.by == "outside" and any(.notified[]?; .rule == "changements-de-droits" and any(.channels[]; .kind == "webhook")))] | select(length > 0) | "ok"'
}
checks=(types shares elr features certs fenced controller_warn controller_severe rules crossed acls)
labels=("groups of the four types, three share groups (kafka4)" "share groups: healthy, stopped without member, lag unreadable (kafka4)" "the five states of the ELR of prod.paiements.ordres-v2 (kafka4)"
	"features finalized (kafka4)" "certificates: client under 7 days, one expired, eight brokers together (kafka4)" "broker 4 isolated and broker 9 lost (isole)"
	"controller_lost, alert: one of three (controleur)" "controller_lost, severe: the quorum does not answer (controleur2)"
	"every rule replayed over 15 days, chute-production on its 6 planned falls (regles)" "chute-production crossed now (regles)" "ACL added outside Koncierge, told to the webhook (regles)")
done_=()
for _ in "${checks[@]}"; do done_+=(""); done
# The 15 days of `regles` replay in about 90 s, then a rule takes a few seconds to replay and a notification of events waits
# a minute to group a burst: give up on a state after 6 minutes and say which.
echo "waiting for the simulated clusters (about 3 minutes)..."
start=$SECONDS
while ((SECONDS - start < 360)); do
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
	[ -n "${done_[$i]}" ] || { echo "FAILED, not reached: ${labels[$i]}" >&2; failed=1; }
done
((failed == 0)) || { echo "the demo is not what it should be, see $log and $hooklog" >&2; exit 1; }
echo "ready after $((SECONDS - start)) s; ${done_[8]}; $(grep -c ' POST ' "$hooklog" || true) notifications received by the receiver ($hooklog)"

cat <<MSG

Koncierge v17 demo: $link  (account ops, password $pass)
What changed and what to look at:
  1. Kafka 4.x (cluster « Kafka 4.x »): consumers have a type (classic, consumer, share, streams) and the lists filter on it: $link/c/kafka4/org?tab=groups&type=share (the blocks « Type », the column, 3 share groups); a share group stopped without member has its own page, its lag per partition and its verdict « Arrêté »: $link/c/kafka4/g/paiements-relances-batch (and securite-alertes-triage, whose lag is unreadable); the five partitions of $link/c/kafka4/t/prod.paiements.ordres-v2?tab=partitions say their ELR and who the partition waits for; the home $link/c/kafka4 has the panel « Version et features » and the card « Certificats » (client certificate in 6 days, eight brokers together, a registry expired).
  2. Broker and controllers: $link/c/isole shows the broker 4 isolated (it still answers, the controller set it aside) next to the broker 9 lost, with one card each; $link/c/controleur says « contrôleur perdu » as an alert (two voters of three answer) and $link/c/controleur2 as severe (the quorum no longer answers).
  3. Rules (cluster « Règles », 15 days replayed): $link/c/regles/alerts has the section « Règles » (chute-production « aurait sonné 6 fois » or a little more: a long fall is cut in two when the replay missed a slice of 5 minutes, with its strip of 15 days and its episodes, pic-trafic, a rule that never rings, creux-web at 3 min, one « non rejouable », the two rules on events); $link/c/regles has the card of chute-production crossed now on prod.paiements (value, reference of the day before) which leads to its curve with the reference and the limit; $link/c/regles/events?win=15d has the journal with the column « Notifié » (webhook, team donnees) and the ACL added then removed « hors de Koncierge » ($link/c/regles/events?win=15d&kind=acl).
Ctrl-C stops the server and the receiver.
MSG
wait "$server"
