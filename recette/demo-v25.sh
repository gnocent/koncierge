#!/usr/bin/env bash
# Starts the demo of the v25, « density and comparison » (recette/demo-v25.yaml, demo-v25-cycle.yaml): a simulated cluster, `large`, on a
# COPY of a kept history, SHIFTED so that it ends "now" (KONCIERGE_SHIFT=1 of recette/demo-historique.sh, which does the copy, the
# shift, the server, the account and the first checks; this script gives it its configuration, its binary, and an extension that
# is the second half of this file). The original set of data is never written. The binary is built from this worktree with its web
# interface rebuilt in a working copy under /tmp (web/dist of the repository is versioned and is not touched), so that the demo
# shows the code as it is, not a stale web/dist.
# KONCIERGE_SET chooses the set:
#   - cycle (the default): 16 days of the preset cycle-calm (../Koncierge-donnees/2026-11-21-cycle-16j, a cluster of 12 brokers,
#     32 topics, 22 groups, a day and a night in every rate: see its LISEZMOI.md), the last 3 hours of which are NOT in the set: the
#     shift ends the history 3 hours before the start (KONCIERGE_SHIFT_BACK=10800) and the server REPLAYS them with the preset cycle
#     (sim_replay), whose simulator plays its incidents from its 50th minute: a production that doubles, one that falls to a fifth, a
#     group that reads half of what is produced, a topic and a group that are new. They are IN the last hours whatever the weekday and
#     the hour of the start (the shift is by whole weeks, so the end of a kept history falls on any moment of the week), and the
#     pass of the usual, which reads the last hour, finds them; they go on for about 5 hours after the start (the preset ends them
#     at its 8th hour), then everything is back to its cycle;
#   - 39j: the kept history of 39 days of the demo of the history (the cluster pessimistic10, 2,500 topics, whose rates are all flat:
#     nothing is off its usual, so no pill of a rate, a flat band: what the v25 shows on a set that has no gap).
# One local account, ops, with one fixed password, demo-historique-pass (simulated data, no real secret). Neither Kafka nor Docker.
# KONCIERGE_PORT is the port (8125 by default, never 8100), KONCIERGE_HOST the address put in the links (localhost), KONCIERGE_WORK
# the working folder of the server and KONCIERGE_BUILD the one of the build (both under /tmp, both removed at the end),
# KONCIERGE_BIN a binary to run instead of building one, KONCIERGE_DATASET the `brut` folder of the set (see demo-historique.sh).
# With KONCIERGE_DEMO_CHECK=1 the script proves by HTTP what the specs could not prove on 12 hours of history (the usual of 7 days,
# the week before, the band, the grid of 72 hours...), says one verdict per line (ok, ÉCHEC, or "non applicable" with its reason,
# which is not counted green), stops the server and exits 1 if a line is red. The start takes about five minutes (build, copy and
# shift, first pass of the usual).
# With KONCIERGE_DEMO_SPEC=1 it does the same (the checks included) and, once the first pass of the usual is in, also runs the Playwright
# spec web/e2e/history-v25.spec.ts against this server (web/playwright.history.config.ts, which starts no server of its own): what the
# v25 shows on screen with days of history, objects chosen by the API, the screen compared with the API. One line per case (ok, failed,
# or skipped = non applicable, with its reason), then a verdict; the server stops and the exit status is 1 if a case is red. It needs
# web/node_modules (npm ci in web/) and the browser of Playwright. A failure keeps web/test-results-history (the traces).
set -euo pipefail

# --- The second half: what demo-historique.sh sources once the session is open -----------------------------------------------
# Lines of the checks: `ok`, `red` or `na` (not applicable), a label and what was measured.
v25_ok=0 v25_red=0 v25_na=0 v25_waited=0
v25_line() {
	case "$1" in
		ok) echo "ok : $2 : $3"; v25_ok=$((v25_ok + 1)) ;;
		na) echo "non applicable : $2 : $3"; v25_na=$((v25_na + 1)) ;;
		*) echo "ÉCHEC : $2 : $3" >&2; v25_red=$((v25_red + 1)); failed=1 ;;
	esac
}
uri() { jq -rn --arg s "$1" '$s | @uri'; }
# Reads a route into a file of the working folder, and says whether it answered.
v25_fetch() { get "$2" > "$work/$1.json" 2> /dev/null || { echo '{}' > "$work/$1.json"; return 1; }; }

# With a replay (the set cycle), the server plays its last hours at KONCIERGE_REPLAY_SPEED times the real pace before it reads live, and the
# passes of the usual it makes meanwhile read a last hour that is not the end yet: wait for the replay to have caught up (the time it
# takes, and a margin) before the checks look at the pills.
v25_wait_replay() {
	[ -n "${replay_s:-}" ] || return 0
	local need=$((replay_s / ${replay_speed:-240} + 20)) have=$(((($(date +%s%3N)) - started) / 1000))
	if ((have < need)); then
		echo "attente de la fin du rejeu de $((replay_s / 60)) minutes (au pas de ${replay_speed:-240} fois le réel) : $((need - have)) s"
		sleep $((need - have))
	fi
	# A pass of the usual made during the replay is kept until it is 30 minutes old (on the clock of the replay, which is the real one once
	# it has caught up): ask for one now, and give it the seconds it takes, so that the pills are those of the last hour of the replay.
	get "clusters/$cl/topics?limit=1" > /dev/null 2>&1 || true
	sleep 8
}

# The usual of the topics comes from a pass that runs in the background after the start, and a rate needs two readings of the live
# cluster: wait for both, 2 minutes at most (what was not there by then is reported as it is).
v25_wait_usual() {
	local n b s=$SECONDS
	while ((SECONDS - s < 120)); do
		v25_fetch topics "clusters/$cl/topics?sort=bytes_rate&desc=true&limit=10000" || true
		n=$(jq '[.items[]? | select(.usual.rate.value != null)] | length' "$work/topics.json")
		b=$(jq '[.items[]? | select((.bytes_rate // 0) > 0)] | length' "$work/topics.json")
		((n > 0 && b > 0)) && break
		sleep 3
	done
	v25_waited=$((SECONDS - s))
	return 0
}

# The real objects of the demo, chosen in the data: the topic that is produced the most (in bytes), a group that is late and reads.
v25_pick() {
	v25_fetch topics "clusters/$cl/topics?sort=bytes_rate&desc=true&limit=10000" || true
	v25_fetch groups "clusters/$cl/groups?sort=lag&desc=true&limit=1000" || true
	v25_topic=$(jq -r '.items[0].name // empty' "$work/topics.json")
	# A group that is behind and still reads (its catch-up has a meaning), else the most behind one.
	v25_group=$(jq -r '(.items // []) as $i | ([$i[] | select((.lag // 0) > 0 and (.rate // 0) > 0)] | first // $i[0]).name // empty' "$work/groups.json")
	v25_gtopic=$(jq -r --arg g "$v25_group" '.items[]? | select(.name == $g) | .topics_by_lag[0].topic // .topics[0] // empty' "$work/groups.json")
	v25_glag=$(jq -r --arg g "$v25_group" '.items[]? | select(.name == $g) | .lag // 0' "$work/groups.json")
	# The topics that are off their usual (the last hour against the median of the same hour over 7 days; floor of 2 msg/s on the usual),
	# the most above it and the most below it, and a topic that has no usual at all (a new one: the fewest days of reference).
	v25_up=$(jq -r '[.items[]? | select((.usual.rate.value // 0) >= 2 and .usual.rate.now != null) | {n: .name, c: ((.usual.rate.now - .usual.rate.value) / .usual.rate.value)}] | sort_by(.c) | (last // empty) | select(.c >= 0.3) | .n' "$work/topics.json")
	v25_down=$(jq -r '[.items[]? | select((.usual.rate.value // 0) >= 2 and .usual.rate.now != null) | {n: .name, c: ((.usual.rate.now - .usual.rate.value) / .usual.rate.value)}] | sort_by(.c) | (first // empty) | select(.c <= -0.3) | .n' "$work/topics.json")
	v25_new=$(jq -r '[.items[]? | select(.usual.rate.value == null and .usual.rate.now != null) | {n: .name, d: (.usual.rate.days // 0)}] | sort_by(.d) | (first // empty) | .n' "$work/topics.json")
}

# What the API says of a topic against its usual, in words: "190 msg/s the last hour, 95 usually (+100 %)".
v25_gap() {
	jq -r --arg t "$1" '.items[]? | select(.name == $t) | .usual.rate | if .value != null and .now != null then "\(.now * 10 | round / 10) msg/s la dernière heure, \(.value * 10 | round / 10) d\u0027habitude (\(if .value > 0 then ((.now - .value) / .value * 100 | round) else 0 end | if . > 0 then "+\(.)" else "\(.)" end) %)" else "\(.now // 0 | . * 10 | round / 10) msg/s la dernière heure, pas d\u0027habitude connue (\(.days // 0) jour(s) de mesure sur 7)" end' "$work/topics.json"
}

v25_checks() {
	local now day=86400000 q r hm k n dmin dmax withusual kr kl kp t0 t1 h cmin cmax nrows nn npos meas parts ng ns nm pmax pn nb ne
	now=$(date +%s%3N)
	echo "contrôles de la v25 (topic : ${v25_topic:-aucun}, groupe : ${v25_group:-aucun}, topic du groupe : ${v25_gtopic:-aucun})"
	echo "attente de la première passe de l'habituel et d'un premier débit en direct : $v25_waited s (2 minutes au plus)"
	if [ -n "${replay_s:-}" ]; then
		echo "historique : du $(fr "$first_ms") au $(fr "$hist_end") UTC ($(awk -v a="$first_ms" -v b="$hist_end" 'BEGIN { printf "%.1f", (b - a) / 86400000 }') jours), puis $((replay_s / 60)) minutes rejouées par le serveur, puis le direct"
	else
		echo "historique : du $(fr "$first_ms") au $(fr "$hist_end") UTC ($(awk -v a="$first_ms" -v b="$hist_end" 'BEGIN { printf "%.1f", (b - a) / 86400000 }') jours), puis le direct"
	fi

	# (a) the usual of the topics, after the first pass.
	r=$(jq -r '[.items[]? | select(.usual.rate.value != null)] as $k | (.items | length) as $n | "\($k | length) \($n) \([$k[].usual.rate.days] | min // 0) \([$k[].usual.rate.days] | max // 0) \([.items[]? | select(.usual != null)] | length)"' "$work/topics.json")
	read -r k n dmin dmax withusual <<< "$r"
	if ((n > 0 && k * 100 >= n * 20)); then
		v25_line ok "(a) topics : usual.rate.value" "$k topics sur $n (${withusual} portent usual), jours connus de $dmin à $dmax sur 7 (seuil : 20 % des topics)"
	else
		v25_line red "(a) topics : usual.rate.value" "$k topics sur $n (${withusual} portent usual), jours de $dmin à $dmax sur 7 : sous le seuil de 20 % des topics"
	fi

	# (b) the usual of the groups.
	r=$(jq -r '(.items | length) as $n | "\($n) \([.items[]? | select(.usual.read.value != null)] | length) \([.items[]? | select(.usual.lag.value != null)] | length) \([.items[]? | select(.usual.read_p95.value != null)] | length)"' "$work/groups.json")
	read -r n kr kl kp <<< "$r"
	if ((n > 0 && kr * 5 >= n && kl * 5 >= n && kp * 5 >= n)); then
		v25_line ok "(b) groupes : usual.read, usual.lag, usual.read_p95" "sur $n groupes : read $kr, lag $kl, read_p95 $kp (seuil : 20 % des groupes chacun)"
	else
		v25_line red "(b) groupes : usual.read, usual.lag, usual.read_p95" "sur $n groupes : read $kr, lag $kl, read_p95 $kp (seuil : 20 % des groupes chacun)"
	fi

	# (c) the band of the most produced topic over 24 hours.
	if [ -z "$v25_topic" ]; then
		v25_line red "(c) usual-band, 24 h" "aucun topic dans la liste"
	else
		q="clusters/$cl/usual-band?kind=topic_end&key=$(uri "$v25_topic")&from=$((now - day))&to=$now"
		r=$(get "$q" 2> /dev/null | jq -r '"\(.points | length) \(.points | first.t // 0) \(.points | last.t // 0)"' 2> /dev/null || echo "0 0 0")
		read -r n t0 t1 <<< "$r"
		if ((n >= 20)); then v25_line ok "(c) usual-band, 24 h" "$v25_topic : $n points sur 24 heures possibles, de $(date -u -d "@$t0" '+%d/%m %H:%M') à $(date -u -d "@$t1" '+%d/%m %H:%M') UTC (seuil : 20)"
		else v25_line red "(c) usual-band, 24 h" "$v25_topic : $n points sur 24 (seuil : 20), GET $api/$q"; fi
	fi

	# (d) the week before: the same window, 7 days back, as the page asks it for cmp=1w.
	if [ -z "$v25_topic" ]; then
		v25_line red "(d) curve, la semaine d'avant" "aucun topic dans la liste"
	elif ((first_ms > now - 8 * day)); then
		v25_line na "(d) curve, la semaine d'avant" "l'historique ne remonte pas à 8 jours (du $(fr "$first_ms") UTC) : la fenêtre reculée de 7 jours est hors de l'histoire"
	else
		q="clusters/$cl/curve?kind=topic_end&key=$(uri "$v25_topic")&from=$((now - day - 7 * day))&to=$((now - 7 * day))"
		r=$(get "$q" 2> /dev/null | jq -r '"\(.points | length) \(.points | first.t // 0) \(.points | last.t // 0)"' 2> /dev/null || echo "0 0 0")
		read -r n t0 t1 <<< "$r"
		if ((n >= 144)); then v25_line ok "(d) curve, la semaine d'avant" "$v25_topic : $n points, du $(date -u -d "@$t0" '+%d/%m %H:%M') au $(date -u -d "@$t1" '+%d/%m %H:%M') UTC (seuil : 144, la moitié des 288 pas de 5 minutes)"
		else v25_line red "(d) curve, la semaine d'avant" "$v25_topic : $n points (seuil : 144), GET $api/$q"; fi
	fi

	# (e) bytes_rate on the topics, and the sort on it: those that have one come first, in decreasing order, the others after.
	r=$(jq -r '[.items[]? | .bytes_rate] as $v | ($v | map(select(. != null))) as $k | ($k | length) as $nk | (($k | sort | reverse) == $k) as $dec | (($v[0:$nk] | all(. != null))) as $front | "\($v | length) \($nk) \($k | map(select(. > 0)) | length) \($dec) \($front)"' "$work/topics.json")
	read -r n nk npos dec front <<< "$r"
	if ((nk > 0 && npos > 0)) && [ "$dec" = true ] && [ "$front" = true ]; then
		v25_line ok "(e) bytes_rate et tri sort=bytes_rate" "$nk topics sur $n portent bytes_rate ($npos au-dessus de 0), triés par ordre décroissant, les autres à la fin"
	else
		v25_line red "(e) bytes_rate et tri sort=bytes_rate" "$nk topics sur $n portent bytes_rate ($npos au-dessus de 0), décroissant : $dec, présents en tête : $front"
	fi

	# (f) the grid of the lag by partition, 72 hours.
	if [ -z "$v25_group" ] || [ -z "$v25_gtopic" ]; then
		v25_line red "(f) lag-grid, 72 colonnes" "aucun groupe avec un topic dans la liste"
	else
		q="clusters/$cl/groups/$(uri "$v25_group")/lag-grid?topic=$(uri "$v25_gtopic")"
		r=$(get "$q" 2> /dev/null | jq -r '[.rows[]?.cells[]?] as $c | "\(.hours // 0) \([.rows[]? | .cells | length] | min // 0) \([.rows[]? | .cells | length] | max // 0) \(.rows | length // 0) \($c | map(select(. != null)) | length) \($c | map(select(. != null and . > 0)) | length) \(.measured // 0) \(.partitions // 0) \([range(0; 72) as $i | select(any(.rows[]?; .cells[$i] != null))] | length)"' 2> /dev/null || echo "0 0 0 0 0 0 0 0 0")
		read -r h cmin cmax nrows nn npos meas parts hm <<< "$r"
		if ((h == 72 && cmin == 72 && cmax == 72 && nn > 0 && npos > 0)); then
			v25_line ok "(f) lag-grid, 72 colonnes" "$v25_group sur $v25_gtopic : $h colonnes, $nrows lignes (sur $meas partitions mesurées, $parts au topic), $nn cellules mesurées dont $npos au-dessus de 0, sur $hm heures de 72 qui portent une mesure"
		else
			v25_line red "(f) lag-grid, 72 colonnes" "$v25_group sur $v25_gtopic : hours $h, cellules par ligne de $cmin à $cmax, $nrows lignes, $nn cellules mesurées dont $npos au-dessus de 0, GET $api/$q"
		fi
	fi

	# (g) the flow, as the link of the demo asks for it (the topics and the groups one by one): the lag of the last 6 hours of the group nodes.
	q="clusters/$cl/flow?level=topics"
	r=$(get "$q" 2> /dev/null | jq -r '([.groups[]? | select(.id | startswith("g:")) | .id]) as $g | (.lag_series // {}) as $s | "\($g | length) \($s | length) \([$g[] | select($s[.] != null)] | length) \([$s[]?.v | length] | max // 0) \([$s[]?.v[]? | select(. != null)] | length)"' 2> /dev/null || echo "0 0 0 0 0")
	read -r ng ns nm pmax pn <<< "$r"
	if ((ng > 0 && nm > 0 && pn > 0)); then
		v25_line ok "(g) flux : lag_series" "$ng nœuds de groupe, $nm portent lag_series (jusqu'à $pmax points, $pn mesurés au total)"
	else
		v25_line red "(g) flux : lag_series" "$ng nœuds de groupe, $ns séries, $nm nœuds avec série, $pn points mesurés, GET $api/$q"
	fi

	# (h) nothing changed the cluster under the history: no event cluster_changed (the problem and the original are the lines above).
	q="clusters/$cl/events?types=cluster_changed&from=$((first_ms - day))&to=$((now + 60000))&limit=10"
	r=$(get "$q" 2> /dev/null | jq -r '.items | length' 2> /dev/null || echo erreur)
	if [ "$r" = 0 ]; then v25_line ok "(h) aucun événement cluster_changed" "0 événement depuis le début de l'historique ; le problème cluster_changed et le jeu original sont aux lignes plus haut"
	else v25_line red "(h) aucun événement cluster_changed" "$r événement(s), GET $api/$q"; fi

	# (i) the « Volume » view of the brokers: without agents, the bytes in are estimated; the grid of the bytes in has nothing to say.
	r=$(get "clusters/$cl/brokers" 2> /dev/null | jq -r '(.volume // []) as $v | "\($v | length) \([$v[] | select(.bytes_in != null)] | length) \([$v[] | select(.bytes_in_estimated == true)] | length) \([$v[] | select(.source == "none")] | length)"' 2> /dev/null || echo "0 0 0 0")
	read -r n nb ne ns <<< "$r"
	if ((n > 0 && nb > 0 && ne == nb)); then v25_line ok "(i) vue « Volume » des brokers" "$n brokers, $nb avec un débit entrant estimé (≈), $ns sans agent ; pas de débit sortant, il vient de l'agent seul"
	else v25_line red "(i) vue « Volume » des brokers" "$n brokers, $nb avec bytes_in, $ne estimés, $ns sans agent"; fi
	r=$(get "clusters/$cl/brokers/bytes-in-grid" 2> /dev/null | jq -r '"\(.on) \(.with)"' 2> /dev/null || echo "erreur")
	v25_line na "(i') grille du débit entrant par broker" "ce jeu n'a pas d'agents de métriques (grille : on=${r% *}, brokers mesurés=${r#* }) : la grille n'a rien à montrer, la vue dit qu'il n'y a pas d'agent"
	echo "contrôles de la v25 : $v25_ok ok, $v25_red ÉCHEC, $v25_na non applicable (non compté vert)"
}

# The message of the set cycle: the objects that are off their usual, found by the API, each with its figures.
ext_message_cycle() {
	local up down new g tc
	up=$(uri "$v25_up")
	down=$(uri "$v25_down")
	new=$(uri "$v25_new")
	g=$(uri "$v25_group")
	tc=${v25_up:-$v25_topic}
	cat << MSG

Démo v25 « densité et comparaison » : $link  (compte ops, mot de passe $pass)
Cluster simulé « Cycle », 12 brokers, $(jq '.items | length' "$work/topics.json") topics, $(jq '.items | length' "$work/groups.json") groupes. Chaque débit suit le jour et la nuit (la nuit est au tiers du sommet).
16 jours simulés décalés pour finir maintenant (l'original n'est pas touché), les $((replay_s / 60)) dernières minutes rejouées par le serveur avec trois incidents en cours (ils durent environ 5 heures après le démarrage).
À regarder, les objets qui s'écartent de leur habitude (la dernière heure contre la médiane de la même heure sur 7 jours), trouvés par l'API :
  1. Production qui double, ${v25_up:-aucun} : $(v25_gap "$v25_up")
     en-tête du topic : $link/c/$cl/t/$up ; courbe, bande habituelle et semaine d'avant : $link/c/$cl/t/$up?tab=curves&win=24h&usual=band&cmp=1w
  2. Production qui tombe à un cinquième, ${v25_down:-aucun} : $(v25_gap "$v25_down")
     en-tête du topic : $link/c/$cl/t/$down
  3. Lecture qui ralentit, groupe ${v25_group:-aucun} (retard : $v25_glag messages, il ne rattrape pas ; l'hypothèse à sa vitesse habituelle) : $link/c/$cl/g/$g
     grille du retard par partition (onglet Historique) : $link/c/$cl/g/$g?view=history
  4. Topic neuf, sans habitude connue, ${v25_new:-aucun} : $(v25_gap "$v25_new")
     $link/c/$cl/t/$new
  5. Liste des topics, les pastilles de débit et le tri : $link/c/$cl/org?tab=topics&sort=bytes_rate&dir=desc
  6. Liste des groupes, les pastilles de lecture et de retard : $link/c/$cl/org?tab=groups
  7. Flux, mini-courbes de retard : $link/c/$cl/flow?level=topics
  8. Onglet « Évolution » de la vue d'ensemble (brokers sur la période de la frise ; débits estimés, il n'y a pas d'agents) : $link/c/$cl?map=evolution
Ctrl-C arrête le serveur et supprime les dossiers de travail ($work).
MSG
}

ext_message() {
	local t g
	if [ "${KONCIERGE_SET:-cycle}" = cycle ]; then ext_message_cycle; return; fi
	t=$(uri "$v25_topic")
	g=$(uri "$v25_group")
	cat << MSG

Démo v25 « densité et comparaison » : $link  (compte ops, mot de passe $pass)
Cluster simulé « Large », 36 brokers, 2 500 topics, 400 groupes ; 39 jours simulés décalés pour finir maintenant (l'original n'est pas touché).
À regarder (topic le plus produit : $v25_topic ; groupe en retard : $v25_group, $v25_glag messages) :
  1. Liste des topics, volume en octets et tri : $link/c/$cl/org?tab=topics&sort=bytes_rate&dir=desc
  2. Courbe de comparaison (semaine d'avant ; heure d'avant : cmp=1h, veille : cmp=1d) : $link/c/$cl/t/$t?cmp=1w
  3. Groupe en retard et son rattrapage : $link/c/$cl/g/$g
  4. Flux, mini-courbes de retard (blocs messages, volume : lag=vol, temps : lag=time) : $link/c/$cl/flow?level=topics
  5. Grille du retard par partition de ce groupe (onglet Historique) : $link/c/$cl/g/$g?view=history
  6. Onglet « Évolution » de la vue d'ensemble (brokers sur la période de la frise ; débits estimés, il n'y a pas d'agents) : $link/c/$cl?map=evolution
Ctrl-C arrête le serveur et supprime les dossiers de travail ($work).
MSG
}

# The spec of the screens (web/e2e/history-v25.spec.ts) against this server: its own list of cases is the output, the verdict counts the
# red ones; a skipped case says « non applicable » and why, and is not counted green.
v25_spec() {
	local rc=0 out=$work/spec.out
	echo "spec des écrans (web/e2e/history-v25.spec.ts) contre $base :"
	if [ ! -d web/node_modules ]; then
		v25_line red "spec history-v25" "web/node_modules manque : lancer npm ci dans web/ (ou y lier ceux du dépôt principal)"
		return 0
	fi
	(cd web && PATH="$PATH:/usr/local/go/bin" KONCIERGE_HISTORY_URL="$base" KONCIERGE_HISTORY_USER=ops KONCIERGE_HISTORY_PASSWORD="$pass" KONCIERGE_HISTORY_CLUSTER="$cl" \
		npx playwright test -c playwright.history.config.ts --reporter=list) 2>&1 | tee "$out" || rc=${PIPESTATUS[0]}
	local np ns nf
	np=$(grep -Eo '[0-9]+ passed' "$out" | tail -1 | cut -d' ' -f1 || true)
	ns=$(grep -Eo '[0-9]+ skipped' "$out" | tail -1 | cut -d' ' -f1 || true)
	nf=$(grep -Eo '[0-9]+ failed' "$out" | tail -1 | cut -d' ' -f1 || true)
	if ((rc == 0)) && [ -n "${np:-}" ]; then
		v25_line ok "spec history-v25" "${np} cas verts, ${ns:-0} non applicable(s) (sautés, pas comptés verts), ${nf:-0} rouge(s)"
		rm -rf web/test-results-history
	else
		v25_line red "spec history-v25" "${np:-0} verts, ${ns:-0} sautés, ${nf:-?} rouge(s), code $rc ; traces dans web/test-results-history"
	fi
}

# The hooks of demo-historique.sh: before the verdict, choose the objects (waiting for the usual) and, to check, prove; then say.
ext_checks() {
	v25_wait_replay
	v25_wait_usual
	v25_pick
	[ "${KONCIERGE_DEMO_CHECK:-}" != 1 ] || v25_checks
	[ "${KONCIERGE_DEMO_SPEC:-}" != 1 ] || v25_spec
}
[ "${BASH_SOURCE[0]}" = "$0" ] || return 0

# --- The first half: build the binary, then run the demo of the history on it ------------------------------------------------
cd "$(dirname "$0")/.."
root=$(pwd)
port=${KONCIERGE_PORT:-8125}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-v25}
build=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v25-build}
if [ "$port" = 8100 ]; then
	echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2
	exit 1
fi
# The set: the cycle (default) or the 39 days (see the header).
set=${KONCIERGE_SET:-cycle}
case "$set" in
	cycle)
		export KONCIERGE_DATASET=${KONCIERGE_DATASET:-../Koncierge-donnees/2026-11-21-cycle-16j/brut}
		export KONCIERGE_SHIFT_BACK=${KONCIERGE_SHIFT_BACK:-10800} KONCIERGE_MIN_TOPICS=${KONCIERGE_MIN_TOPICS:-25} KONCIERGE_MIN_GROUPS=${KONCIERGE_MIN_GROUPS:-20}
		yaml=recette/demo-v25-cycle.yaml
		;;
	39j) yaml=recette/demo-v25.yaml ;;
	*)
		echo "KONCIERGE_SET : cycle ou 39j" >&2
		exit 1
		;;
esac
export KONCIERGE_SET=$set
for tool in curl jq git tar; do
	command -v "$tool" > /dev/null || { echo "$tool est nécessaire" >&2; exit 1; }
done
if curl -sf "http://127.0.0.1:$port/healthz" > /dev/null; then
	echo "http://127.0.0.1:$port répond déjà : arrêter ce serveur d'abord (ou régler KONCIERGE_PORT)" >&2
	exit 1
fi

bin=${KONCIERGE_BIN:-}
if [ -z "$bin" ]; then
	export PATH="$PATH:/usr/local/go/bin"
	command -v go > /dev/null && command -v npm > /dev/null || { echo "go et npm sont nécessaires (ou KONCIERGE_BIN)" >&2; exit 1; }
	# What the script removes is its own.
	if [ -e "$build" ] && [ -n "$(ls -A "$build" 2> /dev/null)" ] && [ ! -e "$build/.demo-v25-build" ]; then
		echo "$build existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_BUILD" >&2
		exit 1
	fi
	rm -rf "$build"
	mkdir -p "$build/src"
	touch "$build/.demo-v25-build"
	cleanup() { rm -rf "$build"; }
	trap cleanup EXIT
	# The child (demo-historique.sh) stops itself on Ctrl-C; this script waits for it and then removes the build.
	trap ':' INT TERM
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

# The spec mode stops after its verdict, as the check mode does (demo-historique.sh knows only the second).
[ "${KONCIERGE_DEMO_SPEC:-}" != 1 ] || export KONCIERGE_DEMO_CHECK=1
rc=0
KONCIERGE_SHIFT=1 KONCIERGE_PORT=$port KONCIERGE_WORK=$work KONCIERGE_BIN=$bin \
	KONCIERGE_YAML=$yaml KONCIERGE_YAML_PORT=8125 KONCIERGE_YAML_WORK=/tmp/koncierge-demo-v25 \
	KONCIERGE_EXTENSION="$root/recette/demo-v25.sh" \
	bash recette/demo-historique.sh || rc=$?
exit "$rc"
