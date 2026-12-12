#!/usr/bin/env bash
# Starts the demo of the v31 (the eight lots D2b, F1b, C3a, A2a, E3a, F2a, B3a and D3a): one server on simulated clusters, neither Kafka nor
# Docker, with the configuration recette/demo-v31.yaml (the clusters of the demo of each lot and the thresholds and rules of the alerts)
# followed by the clusters of the home of the fleet of the v29 (recette/demo-v29-accueil.yaml: flotte, perdu, jamais and c01 to c37). The
# history of `saturation` (disks that fill), of `split31` (a day of the ends of its partitions) and of `perdu` is written before the start by
# web/e2e/seed, as web/e2e/serve.sh does. Nothing is real: one local account, ops (operator of every cluster and super administrator, which
# the editor of the rules and the objective of the disks ask), with the password demo-v31-pass, printed at the end.
# The size of the fleet: the 40 clusters of the home are kept, for 13 clusters of the lots on top: if the server does not hold,
# KONCIERGE_FLEET=20 keeps the first 20 of the home (flotte, perdu, jamais and c01 to c17), which leaves the lots as they are. I could not
# measure it (nothing was run while this script was written).
# D3a (the remedies) adds no cluster, no preset and no seed: it reads clusters of the other lots (retard, gestes, saturation, demo).
# The binary is built from this worktree with its web interface rebuilt in a working copy under /tmp (web/dist of the repository is
# versioned and is not touched), so that the demo shows the code as it is, on its own port and in its own folders.
# KONCIERGE_PORT is the port (8131 by default, never 8100), KONCIERGE_HOST the address put in the links (localhost), KONCIERGE_WORK
# the working folder of the server and KONCIERGE_BUILD the one of the build (both under /tmp/koncierge-demo-v31, removed at the end
# unless the demo failed: they are kept then for the enquiry), KONCIERGE_BIN a binary to run instead of building one, KONCIERGE_FLEET the
# number of clusters of the home of the v29 to keep (40 by default).
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)
port=${KONCIERGE_PORT:-8131}
host=${KONCIERGE_HOST:-localhost}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-v31}
build=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v31-build}
fleet=${KONCIERGE_FLEET:-40}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
pw=demo-v31-pass # simulated data only
export PATH="$PATH:/usr/local/go/bin"

[[ "$fleet" =~ ^[0-9]+$ ]] && [ "$fleet" -ge 3 ] && [ "$fleet" -le 40 ] || { echo "KONCIERGE_FLEET : un nombre de 3 à 40 (reçu : $fleet)" >&2; exit 1; }

cat << BLOC
Démo v31, lots D2b, F1b, C3a, A2a, E3a, F2a, B3a et D3a. Ce qui change :
  - les seuils livrés (échecs de requêtes, descripteurs de fichiers) sont en vigueur et se règlent dans l'écran ; les règles sur événements
    et les règles « contre les autres brokers du rack » s'écrivent dans l'éditeur ; le rejeu d'une règle se fait sur un autre cluster ;
  - le remplissage visé des disques se règle par cluster, une réassignation se lit broker par broker, sa pause dit ce qui l'a causée ;
  - le découpage des topics se juge (trop peu, trop de partitions, concentré) et se corrige ; la purge d'un topic part des positions des groupes ;
  - l'intérieur d'un broker (écouteurs, journaux, impact réel ou potentiel) ; Connect se pilote (arrêt, offsets, masse, causes probables) ;
    les opérations de maintenance se déclarent et se suivent ; la topologie des consommateurs dit où sont les membres et qui coordonne ;
  - « Que faire ? » propose, sur un problème ou une alerte, les gestes prêts à préparer (D3a).
À regarder, dans l'ordre (attendre environ une minute après le démarrage : les vitesses de lecture se mesurent, les alertes viennent au
premier passage et l'opération de maintenance démarre à la trentième seconde ; connecté en ops, mot de passe $pw) :
  1. D2b, les seuils et les règles : $link/c/thresholds/alerts?view=rules (cluster thresholds, onglet Alertes, « Règles » : les trois seuils livrés en
     cartes, avec l'endroit où ils ne sont pas mesurés, et celui qu'on règle depuis le panneau ; la règle « contre les autres brokers du rack » dit sa
     référence), puis $link/c/thresholds/b/4?win=1h (la courbe d'un broker avec la ligne de la règle) ; $link/c/demo/alerts?view=rules&new=1
     (« Nouvelle règle » : une règle sur événements s'écrit par familles, avec sa phrase ; enregistrer la rend en vigueur sans redémarrage ; le cluster
     demo est en développement : les seuils livrés y sont coupés) ; le rejeu d'une règle se choisit sur un autre cluster ;
  2. F1b, les réassignations : $link/c/atelier/moves (cluster atelier, onglet Réassignations : « Rééquilibrer », « Aperçu », lancer ; tout est simulé,
     sans risque ; ouvrir le travail, $link/c/atelier/moves?job=<n°> : la vue par broker dit qui reçoit et qui donne, le nombre de déplacements à la fois
     se règle ; une pause dit les partitions qui l'ont causée et attend un clic sur « Reprendre ») ; l'objectif de remplissage des disques se règle
     dans $link/settings?section=alerts (compte super administrateur) et se lit sur la courbe d'un disque, $link/c/agents/b/1?win=1h (limite
     d'avertissement à l'objectif, limite critique à 95 %) ; le journal du cluster, $link/c/atelier/journal, replie les changements d'un travail en une ligne ;
  3. C3a, le découpage : $link/c/split31/org?tab=topics&as=split (cluster split31, onglet Topics, vue « Découpage » : les comptes, les topics à trop peu
     et à trop de partitions, les concentrés), puis $link/c/split31/t/clics.web?tab=partitions (trop peu : raisons, seuils, proposition, curseur),
     $link/c/split31/t/audit.connexions?tab=partitions (trop de partitions), $link/c/split31/t/gros.volume?tab=partitions (une partition lourde : les huit
     axes, le rééquilibrage limité au topic) et $link/c/split31/g/clics-agregation/t/clics.web (la purge : groupes du topic en blocs, positions figées et
     datées, aperçu en bandes ; purger est simulé, sans risque) ;
  4. A2a, l'intérieur d'un broker : $link/c/agents/b/1 (écouteurs, journaux, santé interne, impact « Et si ce broker tombait ? » avec les groupes en
     barres et le coordinateur), puis $link/c/agents/b/3 (écouteur de réplication annoncé en adresse IP) et $link/c/mute/b/7 (broker muet : ce qui est tombé
     d'office, en direct) ; l'impact d'un broker perdu à une date passée est donné plus bas, quand le serveur est prêt ;
  5. E3a, Connect se pilote : $link/c/pilote/connect?connect=main&connector=orders-source (cluster pilote : « Arrêter » avec son aperçu de ce que cela
     libère, puis les offsets d'une source arrêtée qu'on change ou remet à zéro, chacun après un aperçu ; tout est simulé, sans risque),
     $link/c/pilote/connect?connect=main&connector=audit-sink (une tâche en échec : causes probables avec leur preuve et leurs gestes, groupe du sink),
     $link/c/pilote/connect?connect=main&q=clickstream (filtrer, cocher, mettre en pause ou reprendre en masse, bilan ligne par ligne), puis
     $link/c/pilote-depot/connect?connect=main&connector=clickstream-archive (« Arrêter » : l'avertissement qu'un dépôt pilote ce Connect) ;
  6. F2a, les opérations : $link/c/maintenance/operations (cluster maintenance : six machines redémarrées l'une après l'autre dès la trentième seconde
     de la démo ; la frise, l'attente que les réplicas rattrapent, le contrôle de chaque unité face à son état d'avant), puis
     $link/c/maintenance/operations?declare=1&kind=system_patches&unit=machine&hours=1 (déclarer une opération : l'aperçu dit ce que la perte d'une
     machine ferait aux topics dont le minimum égale le facteur ; déclarer est simulé, sans risque) et $link/c/maintenance/alerts (l'alerte qu'une
     opération attend) ; une opération terminée a son bilan, avec l'élection des leaders préférés (simulée) ;
  7. B3a, la topologie des consommateurs : $link/c/topologie/org?tab=groups&as=topology (sous-réseaux, cartes par adresse, racine des client.id,
     adresse partagée par 37 membres), $link/c/topologie/org?tab=groups&as=topology&side=brokers (chaque broker : ce qu'il coordonne, les partitions
     de __consumer_offsets qu'il mène), $link/c/topologie/org?tab=groups&as=table (colonnes Coordinateur et Répartition), puis
     $link/c/topologie/g/orders-enricher (4 partitions pour 3 membres : la répartition, la cause, le coordinateur, le leader),
     $link/c/topologie/g/orders-enricher?view=rebalances (leader et durée de chaque affectation) et $link/c/topologie/g/notifications-dispatcher
     (12 membres pour 6 partitions : six n'ont rien à lire) ;
  8. D3a, « Que faire ? » : $link/c/retard (panneau des problèmes : le bouton à côté d'un problème de rétention ou de retard, un geste par groupe, cinq au
     plus ; « Préparer » ouvre le formulaire rempli et son aperçu, sans rien écrire), $link/c/gestes (exposition d'un broker),
     $link/c/saturation/alerts (disque plein : l'encadré sur l'alerte, la rétention du plus gros topic) et $link/settings?section=alerts (les
     procédures). Les gestes sont simulés, sans risque.
Rien n'est écrit d'avance dans l'audit : il ne montre que ce qui est fait pendant la visite ($link/audit). L'accueil ($link/) porte les 13 clusters des lots et $fleet clusters de l'accueil de la flotte (v29).

BLOC

if [ "$port" = 8100 ]; then
	echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2
	exit 1
fi
for dir in "$work" "$build"; do
	case "$dir" in
		*..*) echo "$dir : pas de « .. » dans les dossiers de travail" >&2; exit 1 ;;
		/tmp/koncierge-demo-v31*) ;;
		*) echo "$dir : les dossiers de travail doivent être sous /tmp/koncierge-demo-v31 (le script les supprime)" >&2; exit 1 ;;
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
	if [ -e "$build" ] && [ -n "$(ls -A "$build" 2> /dev/null)" ] && [ ! -e "$build/.demo-v31-build" ]; then
		echo "$build existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_BUILD" >&2
		trap - EXIT
		exit 1
	fi
	command -v npm > /dev/null || { echo "npm est nécessaire (ou KONCIERGE_BIN)" >&2; exit 1; }
	rm -rf "$build"
	mkdir -p "$build/src"
	touch "$build/.demo-v31-build"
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
	sed -e "s/0.0.0.0:8131/0.0.0.0:$port/" -e "s#/tmp/koncierge-demo-v31#$work#" recette/demo-v31.yaml
	awk -v n="$fleet" 'seen && count < n { print; count++ } /^clusters:/ { seen = 1 }' recette/demo-v29-accueil.yaml
} > "$config"
dup=$(grep -o '{id: [a-z0-9-]*' "$config" | sort | uniq -d || true)
[ -z "$dup" ] || { echo "des clusters portent le même id : $dup" >&2; exit 1; }

# The history of `perdu` (unreachable, a closed address, but not never joined), the three days of the disks of `saturation` and the day of the
# ends of the partitions of `split31`, written before the start (web/e2e/serve.sh does the same).
(cd "$root" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false nice -n 10 go build -trimpath -o "$work/seed" ./web/e2e/seed) || { echo "la construction de web/e2e/seed a échoué" >&2; exit 1; }
"$work/seed" -data "$work/data" -cluster saturation -timeline "" -lost perdu -split split31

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

# The links that hold a date: the replay of `demo` is read in 30 s and a machine of it is lost 2 to 7 minutes after the start of its past
# (about 8 to 13 minutes ago), so the date is taken ten minutes ago, now that the server runs.
at=$(( ($(date +%s) - 600) * 1000 ))
echo "A2a, l'impact d'un broker perdu à une date passée : $link/c/demo?at=$at (la carte marque le broker perdu ; l'ouvrir donne $link/c/demo/b/<n°>?at=$at : « ce qui est tombé » d'office, d'après une capture d'avant son départ)."
echo "D3a, un problème à une date passée : $link/c/demo?at=$at (« Que faire ? » n'y donne que le catalogue, sans geste)."
echo "prêt : $link (compte ops, mot de passe $pw ; données simulées, rien de réel). Ctrl-C arrête la démo et supprime $work."
wait "$server" || true
echo "koncierge s'est arrêté, voir $log" >&2
exit 1
