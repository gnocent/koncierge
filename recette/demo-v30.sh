#!/usr/bin/env bash
# Starts the demo of the v30 (the ten lots B1, B2b, C1b, C2, D2, E1, E2, F1, G1 and H0): one server on simulated clusters, neither Kafka nor
# Docker, with the configuration recette/demo-v30.yaml (the clusters of the demo of each lot and the thresholds of the alerts) followed by
# the clusters of the home of the fleet of the v29 (recette/demo-v29-accueil.yaml: flotte, perdu, jamais and c01 to c37). The history of
# `histoire` (fifteen days of its connectors) and of `perdu` is written before the start by web/e2e/seed, as web/e2e/serve.sh does. Nothing
# is real: one local account, ops (operator of every cluster and super administrator, which the editor of the rules asks), with the
# password demo-v30-pass, printed at the end.
# The size of the fleet: the 40 clusters of the home are kept, for 9 clusters of the lots on top (the demo of the v29 ran 44 clusters, 11 of
# which replay their past; this one has 49, 14 of which do): if the server does not hold, KONCIERGE_FLEET=20 keeps the first 20 of the home (flotte, perdu,
# jamais and c01 to c17), which leaves the lots as they are. I could not measure it (nothing was run while this script was written).
# The binary is built from this worktree with its web interface rebuilt in a working copy under /tmp (web/dist of the repository is
# versioned and is not touched), so that the demo shows the code as it is, on its own port and in its own folders.
# KONCIERGE_PORT is the port (8129 by default, never 8100), KONCIERGE_HOST the address put in the links (localhost), KONCIERGE_WORK
# the working folder of the server and KONCIERGE_BUILD the one of the build (both under /tmp/koncierge-demo-v30, removed at the end
# unless the demo failed: they are kept then for the enquiry), KONCIERGE_BIN a binary to run instead of building one, KONCIERGE_FLEET the
# number of clusters of the home of the v29 to keep (40 by default).
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)
port=${KONCIERGE_PORT:-8129}
host=${KONCIERGE_HOST:-localhost}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-v30}
build=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v30-build}
fleet=${KONCIERGE_FLEET:-40}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
pw=demo-v30-pass # simulated data only
export PATH="$PATH:/usr/local/go/bin"

[[ "$fleet" =~ ^[0-9]+$ ]] && [ "$fleet" -ge 3 ] && [ "$fleet" -le 40 ] || { echo "KONCIERGE_FLEET : un nombre de 3 à 40 (reçu : $fleet)" >&2; exit 1; }

cat << BLOC
Démo v30, lots B1, B2b, C1b, C2, D2, E1, E2, F1, G1 et H0. Ce qui change :
  - le retard se lit en pente (monte, stable, baisse), en temps de vidange et en deux classes ; la configuration d'un topic dit d'où vient
    chaque valeur et ce que sa rétention garde vraiment ; le Flux filtre ce qui va mal et compare à un autre moment ;
  - les règles d'alerte se créent et se rejouent dans l'écran (compte super administrateur) ; Connect et le registre de schémas ont leur histoire
    datée ; une réassignation a sa portée, sa durée estimée et son suivi ;
  - une page d'audit répond à « qui a fait quoi, sur quoi, quand » ; un groupe a de nouveaux gestes (portée par machine, import et export CSV,
    suppression avec restauration, retrait d'un membre statique) ; un message se déplie.
À regarder, dans l'ordre (attendre environ une minute après le démarrage : les vitesses de lecture se mesurent et les alertes viennent au
premier passage ; connecté en ops, mot de passe $pw) :
  1. B1, le retard : $link/c/retard/org?tab=groups&as=table (onglet Consommateurs du cluster retard : pente, vidange, deux classes, état),
     puis $link/c/retard/g/ledger-writer (la page d'un groupe qui monte), $link/c/retard/g/legacy-importer (un état que Kafka a et que Koncierge ne liste pas) ;
  2. H0, le Flux : $link/c/demo/flow?level=topics (cluster demo, onglet Flux : ne garder que ce qui va mal, les raccourcis d'un nœud vers la position
     d'un groupe, ses messages et les schémas du topic, la comparaison à un autre moment sur le passé de 15 minutes de demo), puis $link/c/kafka4/flow?level=topics (même vue, autre cluster) ;
  3. C2, topics et rétention : $link/c/topics30/org?tab=topics&as=table (colonnes de rétention effective, topics techniques masqués par nature), puis
     $link/c/topics30/t/paiements.transactions?tab=config (cluster topics30, un topic, onglet Configuration : d'où vient chaque valeur, laquelle des deux rétentions décide) ;
  4. E1, l'histoire de Connect : $link/c/histoire/connect?connect=main&view=history&win=15d&connector=audit-sink (cluster histoire, onglet Connect,
     « Historique » : la frise des échecs, des redémarrages et des changements, avec le retard du sink dessous) ;
  5. E2, l'histoire des schémas : $link/c/schemas30/schemas?subject=orders-value (cluster schemas30, onglet Schémas : versions datées), puis
     &view=diff (« Différence » entre deux versions) et &view=usage (« Utilisé par » : topics et groupes) ;
  6. D2, les règles : $link/c/retard/alerts?view=rules (cluster retard, onglet Alertes, « Règles » : les règles créées avec leur rejeu, les règles livrées
     qu'on coupe par environnement) ; « Nouvelle règle » ($link/c/retard/alerts?view=rules&new=1&model=lag) : enregistrer, elle est en vigueur sans redémarrage ;
  7. F1, les réassignations : $link/c/atelier/moves (cluster atelier, onglet Réassignations : « Rééquilibrer », choisir une portée, « Aperçu » : durée
     estimée, part du cluster touchée ; tout est simulé, lancer est sans risque), puis $link/c/flotte (une réassignation lancée hors de Koncierge dit qu'elle n'a ni avancement ni fin) ;
  8. B2b, les gestes sur un groupe : $link/c/gestes/g/invoices-static?view=messages (retirer le membre statique), $link/c/gestes/g/legacy-reporting?view=messages
     (supprimer le groupe, puis le restaurer par le journal du cluster : $link/c/gestes/journal), $link/c/gestes/g/history-sink (le croisement de 200 partitions et son saut groupé) ;
  9. C1b, les messages : $link/c/lent/t/clickstream?tab=messages&partition=3&offset=500 (cluster lent, onglet Messages : une adresse partition + offset lit à l'ouverture et déplie le message ; résultat de la lecture, « Exporter ») ;
 10. G1, l'audit, en dernier pour qu'il ait de quoi montrer : $link/audit (« Journal d'audit » : les gestes des étapes 6 à 9, filtrés par cluster, par geste ;
     « Lectures » : $link/audit?show=reads montre la lecture de l'étape 9 ; « Mes actions » : $link/audit?mine=1), puis $link/c/gestes/journal (le même, préfiltré sur un cluster).
Rien n'est écrit d'avance dans l'audit : il ne montre que ce qui est fait pendant la visite. L'accueil ($link/) porte les 9 clusters des lots et $fleet clusters de l'accueil de la flotte (v29).

BLOC

if [ "$port" = 8100 ]; then
	echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2
	exit 1
fi
for dir in "$work" "$build"; do
	case "$dir" in
		*..*) echo "$dir : pas de « .. » dans les dossiers de travail" >&2; exit 1 ;;
		/tmp/koncierge-demo-v30*) ;;
		*) echo "$dir : les dossiers de travail doivent être sous /tmp/koncierge-demo-v30 (le script les supprime)" >&2; exit 1 ;;
	esac
done
for tool in curl jq git tar go; do
	command -v "$tool" > /dev/null || { echo "$tool est nécessaire" >&2; exit 1; }
done
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base répond déjà : arrêter ce serveur d'abord (ou régler KONCIERGE_PORT)" >&2
	exit 1
fi

server=""
good=0
cleanup() {
	trap - EXIT
	[ -z "$server" ] || { kill "$server" 2> /dev/null || true; wait "$server" 2> /dev/null || true; }
	if ((good)); then rm -rf "$work" "$build"; else echo "gardé pour l'enquête : $work et $build" >&2; fi
}
trap cleanup EXIT
trap 'good=1; exit 0' INT TERM

bin=${KONCIERGE_BIN:-}
if [ -z "$bin" ]; then
	# What the script removes is its own.
	if [ -e "$build" ] && [ -n "$(ls -A "$build" 2> /dev/null)" ] && [ ! -e "$build/.demo-v30-build" ]; then
		echo "$build existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_BUILD" >&2
		trap - EXIT
		exit 1
	fi
	command -v npm > /dev/null || { echo "npm est nécessaire (ou KONCIERGE_BIN)" >&2; exit 1; }
	rm -rf "$build"
	mkdir -p "$build/src"
	touch "$build/.demo-v30-build"
	built=$SECONDS
	echo "copie des sources (le web/dist du dépôt n'est pas touché)..."
	git ls-files -z -- go.mod go.sum cmd internal web ':(exclude)web/dist' ':(exclude)web/e2e' | tar --null -T - -cf - | tar -xf - -C "$build/src"
	nm=""
	for d in "$root/web/node_modules" "$(git rev-parse --git-common-dir)/../web/node_modules"; do
		if [ -d "$d" ] && cmp -s "$d/../package-lock.json" "$root/web/package-lock.json"; then nm=$(cd "$d" && pwd); break; fi
	done
	echo "construction de l'interface web..."
	if [ -n "$nm" ]; then
		ln -s "$nm" "$build/src/web/node_modules"
	else
		(cd "$build/src/web" && npm ci --ignore-scripts > "$build/npm.log" 2>&1) || { echo "npm ci a échoué, voir $build/npm.log" >&2; exit 1; }
	fi
	(cd "$build/src/web" && nice -n 10 npm run build > "$build/web.log" 2>&1) || { echo "la construction de l'interface a échoué, voir $build/web.log" >&2; exit 1; }
	echo "construction du binaire..."
	(cd "$build/src" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false nice -n 10 go build -trimpath -o "$build/koncierge" ./cmd/koncierge) || { echo "la construction du binaire a échoué" >&2; exit 1; }
	bin=$build/koncierge
	echo "construit en $((SECONDS - built)) s"
fi

rm -rf "$work"
mkdir -p "$work/data"
log=$work/koncierge.log

# The configuration: the demo's, then the clusters of the home of the fleet (the keys before their `clusters:` line are not repeated;
# only the first $fleet of them are kept).
config=$work/koncierge.yaml
{
	sed -e "s/0.0.0.0:8129/0.0.0.0:$port/" -e "s#/tmp/koncierge-demo-v30#$work#" recette/demo-v30.yaml
	awk -v n="$fleet" 'seen && count < n { print; count++ } /^clusters:/ { seen = 1 }' recette/demo-v29-accueil.yaml
} > "$config"
dup=$(grep -o '{id: [a-z0-9-]*' "$config" | sort | uniq -d || true)
[ -z "$dup" ] || { echo "des clusters portent le même id : $dup" >&2; exit 1; }

# The history of `perdu` (unreachable, a closed address, but not never joined) and the fifteen days of the connectors of `histoire`, written
# before the start (web/e2e/serve.sh does the same).
(cd "$root" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false nice -n 10 go build -trimpath -o "$work/seed" ./web/e2e/seed) || { echo "la construction de web/e2e/seed a échoué" >&2; exit 1; }
"$work/seed" -data "$work/data" -cluster "" -timeline "" -lost perdu -connect histoire

KONCIERGE_PASSWORD=$pw "$bin" user add ops -role operator -config "$config" > /dev/null

"$bin" serve -config "$config" > "$log" 2>&1 &
server=$!
for _ in $(seq 1 60); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge s'est arrêté, voir $log" >&2; exit 1; }
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge ne répond pas, voir $log" >&2; exit 1; }
jq -n --arg n ops --arg p "$pw" '{name: $n, password: $p}' |
	curl -sf -o /dev/null -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login" ||
	{ echo "ops n'a pas pu se connecter, voir $log" >&2; exit 1; }

echo "prêt : $link (compte ops, mot de passe $pw ; données simulées, rien de réel). Ctrl-C arrête la démo et supprime $work."
wait "$server" || true
echo "koncierge s'est arrêté, voir $log" >&2
exit 1
