#!/usr/bin/env bash
# Starts the demo of recette/demo-v16.yaml: five simulated clusters, to judge by eye what v16 adds. `verdicts` is the preset
# with one group for each verdict, `tempete` two groups that rebalance without end, `reculs` positions moved from outside
# Koncierge, `muet` a topic that was written to for 7 days and has stopped, `retention` 24 hours of logs whose start catches up
# the position of groups at different dates. One local account, ops, with one fixed password, demo-v16-pass, printed at the end (simulated data, no real secret). It needs neither Kafka nor Docker. KONCIERGE_BIN is the
# binary to run (bin/koncierge by default), KONCIERGE_HOST the address put in the links (localhost by default). The
# server stops with this script. Run it after make build; the start takes about 2 minutes (7 days to replay for `muet`).
set -euo pipefail
cd "$(dirname "$0")/.."
bin=${KONCIERGE_BIN:-bin/koncierge}
port=8100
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
data=/tmp/koncierge-demo-v16
log=/tmp/koncierge-demo-v16.log
jar=$(mktemp /tmp/koncierge-demo-v16-jar.XXXXXX)
rm -rf "$data"
mkdir -p "$data"
pass=demo-v16-pass # simulated data only
KONCIERGE_PASSWORD=$pass "$bin" user add ops -role none -cluster verdicts=operator,tempete=operator,reculs=operator,muet=operator,retention=operator -config recette/demo-v16.yaml > /dev/null

"$bin" serve -config recette/demo-v16.yaml > "$log" 2>&1 &
server=$!
stop() { kill "$server" 2> /dev/null || true; rm -f "$jar"; }
trap stop EXIT INT TERM
for _ in $(seq 1 60); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge stopped, see $log" >&2; exit 1; }
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge does not answer, see $log" >&2; exit 1; }
jq -n --arg p "$pass" '{name: "ops", password: $p}' |
	curl -sf -c "$jar" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login" > /dev/null ||
	{ echo "ops could not sign in, see $log" >&2; exit 1; }
get() { curl -sf -b "$jar" -H 'X-Requested-With: koncierge' "$api/$1"; }

# What each cluster must have reached before the links are given. A condition prints its answer, empty while it is not met.
stuck() { get clusters/verdicts/groups?limit=100 | jq -r '.items[]? | select(.name == "commandes-facturation") | .verdict.name | select(. == "stuck")'; }
rebalancing() { get clusters/tempete/issues | jq -r '.items[]? | select(.kind == "group_rebalancing") | .kind'; }
rewound() {
	local now
	now=$(date +%s%3N)
	get "clusters/reculs/events?from=$((now - 3600000))&to=$now&types=offsets_rewound,offset_beyond_end&limit=10" | jq -r '[.items[]?] | select(length >= 2) | "ok"'
}
silent() { get clusters/muet/issues | jq -r '.items[]? | select(.kind == "producer_silent") | .kind'; }
checks=(stuck rebalancing rewound silent)
labels=("commandes-facturation judged stuck (verdicts)" "repeated rebalances (tempete)" "positions moved back and past the end (reculs)" "silent topic (muet)")
done_=("" "" "" "")
# The replays of 15 minutes take 30 s, the 7 days of `muet` about 100 s: give up on a state after 4 minutes and say which.
echo "waiting for the simulated clusters (about 2 minutes)..."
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
for i in "${!checks[@]}"; do
	[ -n "${done_[$i]}" ] || echo "note: not reached yet: ${labels[$i]}; the other pages still show their states" >&2
done
echo "ready after $((SECONDS - start)) s"

cat <<MSG

Koncierge v16 demo: $link  (account ops, password $pass)
What to look at:
  1. $link/c/verdicts/org?tab=groups&as=table&sort=verdict : eight groups, the « Verdict » column (rattrapé par la rétention, bloqué, arrêté, partition chaude, lent, sain, inactif, indéterminé) and « Dernière avancée »; the blocks above count and filter them.
  2. $link/c/verdicts/g/commandes-facturation : « Bloqué » in red at the head, above the figures, with its proofs (no position advances for N min on 6 partitions of 6, messages waiting, the 3 members present); in the table of partitions « Dernière avancée » says « n'avance plus » for each. Also signaux-fraude (« Partition chaude ») and ancien-chargeur (« Indéterminé »).
  3. $link/c/tempete : on the home page, « groupes aux rééquilibrages répétés » (stock-reservations, fraud-scorer-v2); click the card for the line of each group (N en 1 h, le plus long 48 s).
  4. $link/c/tempete/g/stock-reservations : the figure « Rééquilibrages », N en 1 h, le plus long 48 s, and the banner « Rééquilibrages répétés », which names the member that comes back; the figure leads to the history. fraud-scorer-v2 says « Changements d'affectation » (consumer protocol).
  5. $link/c/reculs/events : « Positions reculées hors de Koncierge : 6 partitions de commandes.validees.v3, 1 200 000 messages à relire » (commandes-notifications) and « Position au-delà de la fin » (audit-archivage), both marked as alerts. $link/c/reculs/g/audit-archivage shows the lag as about −1 000 000 (amber, « commitée au-delà de la fin du journal »), not 0. To see a reset by Koncierge: Repositionner on $link/c/reculs/g/relance (open to actions, nothing is run by this script); the journal then links the recul to its audit entry.
  6. $link/c/verdicts/org?tab=topics&as=table : the columns « Dernière écriture », « Taille moy. » and « Purgé » after « Débit produit »; compacted topics (audit-log) show « — »; sessions.expirees, kept 5 minutes, has a purge of about 10 msg/s. $link/c/verdicts/t/commandes.validees.v3?tab=partitions : « Producteurs » and « Dernière écriture » after « Taille ».
  7. $link/c/muet : on the home page, « 1 topic muet » (paiements.autorisations.v2, nothing for about 2 h, about 590 msg/min usually, and where the threshold is set: alerts.producer_silent).
  8. $link/c/muet/org?tab=topics&as=table : the same topic with the « muet » badge in the Health column and about 2 h in « Dernière écriture » (« il y a 2 h »).
  9. $link/c/retention/g/export-sessions?view=retention : the retention corridor of a stopped group, one chart per partition (time across, offsets up): the band of the offsets still kept, the black line of the position, the yellow, orange and red zones. sessions.brutes is already overrun (the line leaves the corridor where the red begins, with the messages lost), sessions.enrichies is in danger (less than an hour), sessions.agregees at risk (a few hours), sessions.archive far away. $link/c/retention/g/rapprochement-sessions?view=retention : a group that reads, but slower than the production: its line rises, the start of the log catches it a few hours later. The other pages of the group (verdict « rattrapé par la rétention », problem retention_risk on the home page) lead to the same view. The topic muet of 7, clicked on the home page, opens the « Courbes » tab of the topic.
Ctrl-C stops the server.
MSG
wait "$server"
