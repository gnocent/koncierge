#!/usr/bin/env bash
# Starts the demo of recette/demo-historique.yaml: one simulated cluster, `large`, on a COPY of the kept history of 39 days
# (the base of the load pass of v18 at a tenth of the size: 36 brokers, 2,500 topics, 10,005 partitions, 400 groups), to look
# at the history by eye: a home at a past date, the curve of a topic over 7 days, the strip of 15 days, the journal. The set of
# data is kept outside the repository, read only, and described by its LISEZMOI.md: this script never writes in it, it copies
# it (1.1 GiB) into the working folder and runs the server on the copy. The cluster has the id and the preset of the pass
# (`large`, `pessimistic10`), or the server would not find its history; the retention is a year, or the start would purge it.
# One local account, ops, with one fixed password, demo-historique-pass, printed at the end (simulated data, no real secret).
# It needs neither Kafka nor Docker.
# KONCIERGE_DATASET is the folder of the set of data (the `brut` folder, which holds clusters/large), KONCIERGE_WORK the
# working folder (/tmp/koncierge-demo-historique by default: /tmp is a tmpfs, 1.2 GiB must be free there), KONCIERGE_BIN the
# binary to run (built outside the repository, in the working folder, by default), KONCIERGE_HOST the address put in the
# links (localhost by default), KONCIERGE_PORT the port of Koncierge (8119). With KONCIERGE_DEMO_CHECK=1 the script stops
# after its checks, with the status of the checks, instead of leaving the server running. The server stops with this script
# (Ctrl-C), and the working folder with it. The start takes about a minute (the copy), the server answers in seconds.
# With KONCIERGE_SHIFT=1 the copy is made by recette/decale instead: it shifts every date of the copy by whole weeks and cuts it at
# the instant it ends, so that the history ends a minute or two before the server starts, with no gap to speak of (point
# 11, criterion 7). The shifted history is shorter by what the cut takes off its end (up to a week) and the dates of the checks are
# computed from its first and last capture. The start then takes about three minutes (the tool: copy, conversion, shift, cut), and
# the original is still not touched.
# With KONCIERGE_SHIFT_BACK=<seconds> (and KONCIERGE_SHIFT=1) the tool ends the history that long BEFORE now, and the server replays what is
# missing (sim_replay, at KONCIERGE_REPLAY_SPEED, 240 times the real pace by default), so that the simulator of the server plays the
# first hours of its script in the history, and goes on live: a scenario that starts at the start of the cluster (the preset cycle,
# recette/demo-v25.sh) is then IN the last hours of the history, whatever the weekday and the hour of the start. The replay starts
# between 5 seconds and 5 minutes after the last capture of the shifted history (the server aligns it on a slice of 5 minutes), never before.
# KONCIERGE_MIN_TOPICS and KONCIERGE_MIN_GROUPS (2000 and 300) are what the checks of the home at a past date expect of the set.
# Another demo can reuse all this (recette/demo-v25.sh): KONCIERGE_YAML is its configuration file, which says its port and its working
# folder as KONCIERGE_YAML_PORT and KONCIERGE_YAML_WORK (8119 and /tmp/koncierge-demo-historique by default, like the file here), and
# KONCIERGE_EXTENSION a script that this one sources once the session is open: if it defines ext_checks (run before the verdict, it
# prints its lines and sets failed=1 when one is red) and ext_message (printed instead of the message below), they are used.
set -euo pipefail
cd "$(dirname "$0")/.."
port=${KONCIERGE_PORT:-8119}
host=${KONCIERGE_HOST:-localhost}
dataset=${KONCIERGE_DATASET:-../Koncierge-donnees/2026-11-17-pessimistic10-39j/brut}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-historique}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
cl=large
shift=${KONCIERGE_SHIFT:-}
shift_back=${KONCIERGE_SHIFT_BACK:-} # seconds
replay_speed=${KONCIERGE_REPLAY_SPEED:-240}
min_topics=${KONCIERGE_MIN_TOPICS:-2000}
min_groups=${KONCIERGE_MIN_GROUPS:-300}
back_ms=$((${shift_back:-0} * 1000))
yaml=${KONCIERGE_YAML:-recette/demo-historique.yaml}
yaml_port=${KONCIERGE_YAML_PORT:-8119}
yaml_work=${KONCIERGE_YAML_WORK:-/tmp/koncierge-demo-historique}
if [ -n "$shift_back" ] && [ -z "$shift" ]; then
	echo "KONCIERGE_SHIFT_BACK ne va qu'avec KONCIERGE_SHIFT=1" >&2
	exit 1
fi
for tool in curl jq find du df; do
	command -v "$tool" > /dev/null || { echo "$tool est nécessaire" >&2; exit 1; }
done
# The server of the real data is on 8100: never.
if [ "$port" = 8100 ]; then
	echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2
	exit 1
fi
# Never read another server's answers as the demo's.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base répond déjà : arrêter ce serveur d'abord" >&2
	exit 1
fi

# The set of data: it exists, it holds the history of the cluster, and the copy fits.
if [ ! -d "$dataset" ]; then
	echo "le jeu de données n'existe pas : $dataset (régler KONCIERGE_DATASET sur le dossier « brut » du jeu ; voir ../Koncierge-donnees/LISEZMOI.md)" >&2
	exit 1
fi
if ! compgen -G "$dataset/clusters/$cl/*.db" > /dev/null; then
	echo "le jeu $dataset ne contient pas clusters/$cl/ (des fichiers .db) : régler KONCIERGE_DATASET sur le dossier « brut » du jeu" >&2
	exit 1
fi
need=$(($(du -sb "$dataset" | cut -f1) + 600 * 1024 * 1024)) # the copy, the binary (50 MiB), the growth of the -wal and of meta.db
[ -z "$shift" ] || need=$((need + 2 * $(du -sb "$dataset" | cut -f1))) # the conversion and the shift rewrite the blocks, and the files keep their free pages
probe=$work
while [ ! -e "$probe" ]; do probe=$(dirname "$probe"); done
free=$(df -B1 --output=avail "$probe" | tail -n 1 | tr -d ' ')
if ((free < need)); then
	echo "la place manque sous $probe : $((free / 1048576)) Mio libres, $((need / 1048576)) Mio nécessaires pour la copie du jeu" >&2
	echo "libérer de la place, ou régler KONCIERGE_WORK sur un dossier d'un disque plus grand (par exemple /data/tmp-demo-historique)" >&2
	exit 1
fi
# What the script removes is its own: a folder that is not the one of a previous run is left alone.
if [ -e "$work" ] && [ -n "$(ls -A "$work" 2> /dev/null)" ] && [ ! -e "$work/.demo-historique" ]; then
	echo "$work existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_WORK" >&2
	exit 1
fi
rm -rf "$work"
mkdir -p "$work/data"
touch "$work/.demo-historique"
data=$work/data
log=$work/koncierge.log
pass=demo-historique-pass # simulated data only
server=""
good=0
stop() {
	[ -z "$server" ] || { kill "$server" 2> /dev/null || true; wait "$server" 2> /dev/null || true; }
	# A failure keeps the folder (the log is there); a normal end, or Ctrl-C, removes it.
	if ((good)); then rm -rf "$work"; else echo "gardé pour l'enquête : $work" >&2; fi
}
trap stop EXIT
trap 'good=1; exit 0' INT TERM

# The binary is built outside the repository (the one of bin/ may be the one of a demo that is running).
bin=${KONCIERGE_BIN:-}
if [ -z "$bin" ]; then
	export PATH="$PATH:/usr/local/go/bin"
	command -v go > /dev/null || { echo "go est nécessaire (ou KONCIERGE_BIN)" >&2; exit 1; }
	bin=$work/koncierge
	echo "construction du binaire..."
	CGO_ENABLED=0 GOFLAGS=-buildvcs=false go build -trimpath -o "$bin" ./cmd/koncierge
fi

# A fingerprint of the original (size and date of each file), to say at the end that nothing touched it.
fingerprint() { find "$dataset" -printf '%s %T@ %p\n' | sort -k3; }
before=$(fingerprint)
copy_start=$SECONDS
if [ -z "$shift" ]; then
	echo "copie du jeu de données ($(($(du -sb "$dataset" | cut -f1) / 1048576)) Mio) dans $data..."
	# The original is read only: the copy does not keep its modes, and gets its own.
	cp -R --no-preserve=mode "$dataset/clusters" "$data/"
	chmod -R u+rw "$data"
	echo "copié en $((SECONDS - copy_start)) s"
else
	# The tool copies, converts, shifts and cuts, and says the instants it ended with (ms) in lines `name cluster value`.
	export PATH="$PATH:/usr/local/go/bin"
	command -v go > /dev/null || { echo "go est nécessaire pour KONCIERGE_SHIFT" >&2; exit 1; }
	CGO_ENABLED=0 GOFLAGS=-buildvcs=false go build -trimpath -o "$work/decale" ./recette/decale
	echo "décalage du jeu de données ($(($(du -sb "$dataset" | cut -f1) / 1048576)) Mio) dans $data..."
	"$work/decale" -from "$dataset" -to "$data" ${shift_back:+-back "${shift_back}s"} | tee "$work/decale.out"
	val() { awk -v n="$1" -v c="$cl" '$1 == n && $2 == c { print $3 }' "$work/decale.out"; }
	shift_ms=$(val shift_ms)
	first_ms=$(val first_ms)
	hist_end=$(val end_ms)
	lost_ms=$(val lost_ms)
	[ -n "$shift_ms" ] && [ -n "$first_ms" ] && [ -n "$hist_end" ] && [ -n "$lost_ms" ] || { echo "le décalage n'a pas dit ses dates, voir $work/decale.out" >&2; exit 1; }
	echo "décalé en $((SECONDS - copy_start)) s"
fi

# The file has the default port and the default working folder; another one is put in a copy.
config=$work/koncierge.yaml
sed -e "s/0.0.0.0:$yaml_port/0.0.0.0:$port/" -e "s#$yaml_work#$work#" "$yaml" > "$config"
# With a replay, the server starts its simulator that far in the past: from the last capture of the history (and 5 minutes more, the
# server aligns the start on a slice of 5 minutes, which can take it that much earlier) to now.
if [ -n "$shift_back" ]; then
	replay_s=$((($(date +%s%3N) - hist_end) / 1000 - 305))
	((replay_s > 0)) || { echo "le décalage a fini trop près de la fin de l'historique pour un rejeu" >&2; exit 1; }
	sed -i -e "s/^\( *\)sim: .*/&\n\1sim_replay: ${replay_s}s\n\1sim_speed: $replay_speed/" "$config"
fi
export KONCIERGE_PASSWORD=$pass
"$bin" user add ops -role none -cluster "$cl=reader" -config "$config" > /dev/null
unset KONCIERGE_PASSWORD

started=$(date +%s%3N)
t0=$SECONDS
"$bin" serve -config "$config" > "$log" 2>&1 &
server=$!
for _ in $(seq 1 120); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge s'est arrêté, voir $log" >&2; exit 1; }
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge ne répond pas, voir $log" >&2; exit 1; }

# One session: the cookie in a file.
jq -n --arg n ops --arg p "$pass" '{name: $n, password: $p}' |
	curl -sf -c "$work/jar-ops" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login" > /dev/null ||
	{ echo "ops n'a pas pu se connecter, voir $log" >&2; exit 1; }
get() { curl -sf -b "$work/jar-ops" -H 'X-Requested-With: koncierge' "$api/$1"; }
# shellcheck source=/dev/null
[ -z "${KONCIERGE_EXTENSION:-}" ] || source "$KONCIERGE_EXTENSION"

# The dates of the checks, in ms: a past date of the history, and the oldest day, and the day of the curve.
day=86400000
ms() { echo $(($(date -u -d "$1" +%s) * 1000)); }
if [ -z "$shift" ]; then
	d_home=$(ms '2026-11-10 12:00')
	d_old=$(ms '2026-11-02 12:00')
	d_curve=$(ms '2026-11-16 12:00')
else
	# The dates are those of the shifted history: the middle of it, half a day after its first capture, and the day before its end.
	d_home=$((first_ms + (hist_end - first_ms) / 2))
	d_old=$((first_ms + day / 2))
	d_curve=$((hist_end - day))
fi
fr() { date -u -d "@$(($1 / 1000))" '+%d/%m à %H:%M'; }
# The end of the kept history: the start of the only collection_gap longer than 10 minutes (the 5 minutes of the pass that
# played 36 days at a spaced pace leave a gap of 5 minutes each). It ends when this server read the cluster again.
gaps() { get "clusters/$cl/events?types=collection_gap&from=$(ms 2026-11-01)&to=$(($(date +%s%3N) + 60000))&limit=5000" | jq -c '[.items[] | select(.details.duration_ms > 600000)]'; }
history_end() { if [ -n "$shift" ]; then echo "$((hist_end + back_ms))"; else gaps | jq -r 'select(length == 1) | .[0].ts_lo'; fi; }
top_topic() { get "clusters/$cl/topics?at=$d_curve&sort=partitions&desc=true&limit=1" | jq -r '.items[0].name // empty'; }

# What each part of the demo must have reached before the links are given. A condition prints its answer, empty while it is not met.
live() { # the server answers, with the cluster it was given
	get "clusters/$cl/summary" | jq -r 'select(.live and .counts.topics > 0) | "\(.counts.brokers) brokers, \(.counts.topics) topics, \(.counts.groups) groupes en direct"'
}
unchanged() { # no cluster_changed: the id and the preset are those of the base
	get "clusters/$cl/issues" | jq -r 'select(.items != null and all(.items[]; .kind != "cluster_changed")) | "problèmes : \([.items[].kind] | join(", "))"'
}
home() { # the home at a past date of the history: its topics and its groups
	get "clusters/$cl/summary?at=$d_home" | jq -r --arg d "$(fr "$d_home")" --argjson mt "$min_topics" --argjson mg "$min_groups" 'select(.live == false and .counts.topics >= $mt and .counts.groups >= $mg) | "le \($d) UTC : \(.counts.topics) topics, \(.counts.groups) groupes, \(.counts.partitions) partitions"'
}
oldest() { # nothing purged at the start: the oldest day still answers
	get "clusters/$cl/summary?at=$d_old" | jq -r --arg d "$(fr "$d_old")" --argjson mt "$min_topics" --argjson mg "$min_groups" 'select(.live == false and .counts.topics >= $mt and .counts.groups >= $mg) | "le \($d) UTC : \(.counts.topics) topics, \(.counts.groups) groupes"'
}
curve() { # the curve of a topic over 7 days, up to a past date: points before the start of the server
	local t
	t=$(top_topic) || return 0
	[ -n "$t" ] || return 0
	get "clusters/$cl/curve?kind=topic_end&key=$t&from=$((d_curve - 7 * day))&to=$d_curve&at=$d_curve" |
		jq -r --arg t "$t" --argjson s "$started" 'select((.points | length) >= 100 and (.points | last.t) * 1000 < $s) | "\($t) : \(.points | length) points, du \(.points | first.t | strftime("%d/%m")) au \(.points | last.t | strftime("%d/%m")), tous avant le démarrage"'
}
strip() { # the strip of 15 days that ends with the history: slices that hold captures
	local end
	end=$(history_end) || return 0
	[ -n "$end" ] || return 0
	# 12 days of 15 in the history of the base; in the shifted one, the days it still holds (a part of the first counts for one).
	local want=12
	[ -z "$shift" ] || want=$(((end - first_ms) / day))
	((want <= 15)) || want=15 # the strip has 15 slices at most
	get "clusters/$cl/timeline?from=$((end - 15 * day))&to=$end&buckets=15" |
		jq -r --argjson s "$started" --argjson w "$want" '[.items[] | select((.unknown | not) and .status != "" and .to < $s)] | select(length >= $w) | "\(length) tranches sur 15 portent des captures"'
}
gap() { # one collection_gap, from the end of the history to the start of this server
	if [ -n "$shift" ]; then # no gap of more than 10 minutes, the end of the history is less than that before the start, and this server has read since
		local g
		g=$(gaps) || return 0
		[ "$g" = "[]" ] && ((started - hist_end - back_ms < 600000)) || return 0
		get "clusters/$cl/timeline?from=$((hist_end + 1))&to=$(($(date +%s%3N)))&buckets=1" |
			jq -r --argjson e "$hist_end" --argjson s "$started" --argjson b "$back_ms" 'select(.items[0] != null and (.items[0].unknown | not) and .items[0].status != "") | "aucun trou de plus de 10 minutes : \(($s - $e - $b) / 1000 | floor) s entre la fin de l\u0027historique et le démarrage"'
		return 0
	fi
	gaps | jq -r --argjson s "$started" 'select(length == 1 and .[0].ts_lo < $s and .[0].ts_hi >= $s - 10000) | "un trou, du \(.[0].ts_lo / 1000 | floor | strftime("%d/%m %H:%M")) UTC au \(.[0].ts_hi / 1000 | floor | strftime("%d/%m %H:%M")) UTC"'
}
checks=(live unchanged home oldest curve strip gap)
labels=("le serveur répond" "aucun problème cluster_changed" "résumé à une date passée (home)" "le plus ancien jour répond (rien de purgé)"
	"courbe d'un topic sur 7 jours" "frise de 15 jours" "un seul collection_gap entre la fin de l'historique et le démarrage")
[ -z "$shift" ] || labels[6]="moins de 10 minutes entre la fin de l'historique et le démarrage (critère 7)"
done_=()
for _ in "${checks[@]}"; do done_+=(""); done
# The first reading after the start writes the gap: give up on a state after 3 minutes and say which.
echo "attente des vérifications..."
start=$SECONDS
while ((SECONDS - start < 180)); do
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
	if [ -n "${done_[$i]}" ]; then echo "ok : ${labels[$i]} : ${done_[$i]}"; else echo "ÉCHEC, non atteint : ${labels[$i]}" >&2; failed=1; fi
done
# The original is as it was: same files, same sizes, same dates.
if [ "$(fingerprint)" = "$before" ]; then echo "ok : le jeu original n'a pas bougé (taille et date de chaque fichier)"; else echo "ÉCHEC : le jeu original a changé : $dataset" >&2; failed=1; fi
if declare -F ext_checks > /dev/null; then ext_checks; fi
((failed == 0)) || { echo "la démo n'est pas ce qu'elle devrait être, voir $log" >&2; exit 1; }
echo "prêt $((SECONDS - t0)) s après le lancement du serveur (la copie du jeu en plus : voir plus haut)"

end=$(history_end)
if declare -F ext_message > /dev/null; then
	ext_message
	if [ "${KONCIERGE_DEMO_CHECK:-}" = 1 ]; then
		good=1
		exit 0
	fi
	wait "$server"
	exit 0
fi
end_fr=$(TZ=Europe/Paris date -d "@$((end / 1000))" '+%H:%M (heure de Paris)')
topic=$(top_topic)
if [ -z "$shift" ]; then
	home_txt="le 10 novembre 2026 à 12:00 UTC"
	curve_txt="le 16 novembre à 12:00 UTC"
	curve_span="du 9 au 16 novembre"
	strip_txt="montre l'historique en vert, puis le trou (tranches sans lecture), puis le démarrage de ce serveur ; la même fenêtre arrêtée à la fin de l'historique, $link/c/$cl?win=15d&at=$end, est verte de bout en bout"
	journal_txt="l'évènement « trou de collecte » unique entre la fin de l'historique et le démarrage, et les trous de 5 minutes de la phase espacée de la passe (une lecture toutes les 5 minutes, jusqu'au 14 novembre)"
	limit_txt="l'historique s'arrête le 17 novembre 2026 à $end_fr, puis un trou jusqu'au démarrage de ce serveur ; les dates sont absolues, et plus la démo est lancée tard, plus le trou est long"
else
	home_txt="le $(fr "$d_home") UTC"
	curve_txt="le $(fr "$d_curve") UTC"
	curve_span="du $(date -u -d "@$(((d_curve - 7 * day) / 1000))" '+%d/%m') au $(date -u -d "@$((d_curve / 1000))" '+%d/%m')"
	strip_txt="montre l'historique en vert (il compte moins de 15 jours : le début de la frise est vide), puis le démarrage de ce serveur, sans trou visible ; la même fenêtre arrêtée à la fin de l'historique, $link/c/$cl?win=15d&at=$end, est verte sur tout l'historique"
	journal_txt="aucun évènement « trou de collecte » de plus de 10 minutes entre la fin de l'historique et le démarrage, et les trous de 5 minutes de la phase espacée de la passe (une lecture toutes les 5 minutes)"
	limit_txt="les dates de la base d'origine (2 au 17 novembre) ont été décalées de $((shift_ms / 604800000)) semaine(s), puis coupées à l'instant du lancement : l'historique va du $(fr "$first_ms") au $(fr "$end") UTC, soit moins de 10 minutes avant le démarrage de ce serveur ; $(awk -v l="$lost_ms" 'BEGIN { printf "%.1f", l / 86400000 }') jour(s) de la fin de la base d'origine sont perdus par la coupe"
fi
cat <<MSG

Démo de l'historique de Koncierge : $link  (compte ops, mot de passe $pass)
Un cluster simulé « Large (39 jours simulés) », 36 brokers, 2 500 topics, 10 005 partitions, 400 groupes, sur la copie d'une base de 39 jours (l'original n'est pas touché).
À regarder :
  1. Accueil à une date passée : $link/c/$cl?at=$d_home ($home_txt) montre les 36 brokers, les 2 500 topics et les 400 groupes de ce jour-là ; le curseur de la frise est sur cette date.
  2. Courbe d'un topic sur 7 jours : $link/c/$cl/t/$topic?at=$d_curve&win=7d ($curve_txt) : le débit du topic $topic (le plus gros du cluster en partitions) sur les 7 jours qui précèdent, $curve_span.
  3. Frise : $link/c/$cl?win=15d (en direct, fenêtre de 15 jours) $strip_txt.
  4. Journal sur 15 jours : $link/c/$cl/events?win=15d : $journal_txt.
Limite : $limit_txt. Le serveur lit le cluster simulé en direct après l'historique (les problèmes du direct, comme les disques pleins du preset pessimistic, viennent du simulateur).
Ctrl-C arrête le serveur et supprime le dossier de travail ($work).
MSG
if [ "${KONCIERGE_DEMO_CHECK:-}" = 1 ]; then
	good=1
	exit 0
fi
wait "$server"
