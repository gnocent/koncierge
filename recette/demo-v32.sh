#!/usr/bin/env bash
# Starts the demo of the v32 (the eight lots R0, B3b, F1c, A2b, F2b, E3b, C3b and D3b): one server on simulated clusters, neither Kafka nor
# Docker, with the configuration recette/demo-v32.yaml (the clusters of the demo of each lot) followed by the clusters of the home of the
# fleet of the v29 (recette/demo-v29-accueil.yaml: flotte, perdu, jamais and c01 to c37). The history of `perdu`, of `split31` (a day of the
# ends of its partitions), of `topics32` (fifteen days of ends and sizes) and of the connectors of `histoire` is written before the start by
# web/e2e/seed, as web/e2e/serve.sh does. Nothing is real: one local account, ops (operator of every cluster and super administrator), with
# the password demo-v32-pass, printed at the end.
# The size of the fleet: KONCIERGE_FLEET is the number of clusters of the home of the v29 to keep (20 by default: flotte, perdu, jamais and
# c01 to c17; 40 at most), for 13 clusters of the lots on top.
# The binary is built from this worktree with its web interface rebuilt in a working copy under /tmp (web/dist of the repository is
# versioned and is not touched), so that the demo shows the code as it is, on its own port and in its own folders.
# KONCIERGE_PORT is the port (8132 by default, never 8100), KONCIERGE_HOST the address put in the links (localhost), KONCIERGE_WORK
# the working folder of the server and KONCIERGE_BUILD the one of the build (both under /tmp/koncierge-demo-v32, removed at the end
# unless the demo failed: they are kept then for the enquiry), KONCIERGE_BIN a binary to run instead of building one.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)
port=${KONCIERGE_PORT:-8132}
host=${KONCIERGE_HOST:-localhost}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-v32}
build=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v32-build}
fleet=${KONCIERGE_FLEET:-20}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
pw=demo-v32-pass # simulated data only
export PATH="$PATH:/usr/local/go/bin"

[[ "$fleet" =~ ^[0-9]+$ ]] && [ "$fleet" -ge 3 ] && [ "$fleet" -le 40 ] || { echo "KONCIERGE_FLEET : un nombre de 3 à 40 (reçu : $fleet)" >&2; exit 1; }

cat << BLOC
Démo v32, lots R0, B3b, F1c, A2b, F2b, E3b, C3b et D3b (compte ops, mot de passe $pw). Attendre environ deux minutes après le démarrage : les
vitesses se mesurent, la panne du rack de « racine » vient à la soixantième seconde et l'opération de « maintenance » à la trentième.
  1. R0, les restes de la v30 : avant de changer un schéma, on lit qui le lit et dans quel ordre mettre à jour ; l'audit se lit en chiffres et dit
     les refus ; une durée relative (« les 15 dernières minutes ») s'écrit dans l'adresse d'une lecture de messages.
     $link/c/atelier/schemas  $link/audit  $link/c/atelier/t/orders?tab=messages&partition=0&from=-PT15M
     $link/c/gestes/g/history-sink/t/orders.history?view=partitions
  2. B3b, la topologie des consommateurs : on voit pourquoi une position a disparu, quels groupes ont perdu leur coordinateur et ce qu'un arrêt
     brutal ferait relire.
     $link/c/suite/org?tab=groups&as=table  $link/c/suite/events?win=7d&types=offsets_removed  $link/c/suite/g/billing-archive?view=history&win=7d
  3. F1c, les réassignations : ce que d'autres outils ont laissé (déplacements, limites de débit) se voit et se retire, et chaque refus de Kafka
     est dit en une phrase ; rien n'est lancé sans ton clic, tout est simulé.
     $link/c/flotte/moves  $link/c/atelier/moves  $link/c/atelier/journal
  4. A2b, l'intérieur d'un broker : on lit comment il est parti, combien de fois il a redémarré, ce qui manque à son retour et le contenu de
     chacun de ses répertoires de logs.
     $link/c/jbod/b/2  $link/c/jbod/b/5  $link/c/jbod?map=spread&measure=replicas&by=rack  $link/c/agents/b/1?win=24h&spread=1&mean=1
  5. F2b, les opérations : le bilan dit aussi ce qui s'est passé à côté, et les bandes des opérations se lisent sur les courbes et la carte.
     $link/c/maintenance/operations?win=24h  $link/c/maintenance/events  $link/c/maintenance?map=evolution&measure=replicas
  6. E3b, Connect : on voit les messages écartés dans une file de rebut, la santé des workers et l'historique des échecs d'un connecteur.
     $link/c/rebut/connect?connect=main&health=main  $link/c/rebut/t/dlq.web
     $link/c/histoire/connect?connect=main&view=history&win=15d&connector=audit-sink
  7. C3b, les topics : un message daté dans le futur est signalé, le dernier horodatage de chaque topic est connu, les lots et la compression se
     constatent sur demande.
     $link/c/topics32/org?tab=topics&as=table  $link/c/topics32/t/paiements.transactions?tab=curves&win=7d  $link/c/topics32/t/archive-2023?tab=config
     $link/c/split31/t/hors-regle.demandes?tab=placement
  8. D3b, les alertes liées : quand le rack dc-b tombe, l'alerte « Rack perdu » porte dessous les alertes qui coïncident avec elle.
     $link/c/racine/alerts  $link/c/racine?win=1h
Rien n'est écrit d'avance dans l'audit ($link/audit). L'accueil ($link/) porte les 13 clusters des lots et $fleet clusters de l'accueil de la flotte.

BLOC

if [ "$port" = 8100 ]; then
	echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2
	exit 1
fi
for dir in "$work" "$build"; do
	case "$dir" in
		*..*) echo "$dir : pas de « .. » dans les dossiers de travail" >&2; exit 1 ;;
		/tmp/koncierge-demo-v32*) ;;
		*) echo "$dir : les dossiers de travail doivent être sous /tmp/koncierge-demo-v32 (le script les supprime)" >&2; exit 1 ;;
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
	if [ -e "$build" ] && [ -n "$(ls -A "$build" 2> /dev/null)" ] && [ ! -e "$build/.demo-v32-build" ]; then
		echo "$build existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_BUILD" >&2
		trap - EXIT
		exit 1
	fi
	command -v npm > /dev/null || { echo "npm est nécessaire (ou KONCIERGE_BIN)" >&2; exit 1; }
	rm -rf "$build"
	mkdir -p "$build/src"
	touch "$build/.demo-v32-build"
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
	sed -e "s/0.0.0.0:8132/0.0.0.0:$port/" -e "s#/tmp/koncierge-demo-v32#$work#" recette/demo-v32.yaml
	awk -v n="$fleet" 'seen && count < n { print; count++ } /^clusters:/ { seen = 1 }' recette/demo-v29-accueil.yaml
} > "$config"
dup=$(grep -o '{id: [a-z0-9-]*' "$config" | sort | uniq -d || true)
[ -z "$dup" ] || { echo "des clusters portent le même id : $dup" >&2; exit 1; }

# The history of `perdu` (unreachable, a closed address, but not never joined), the day of the ends of the partitions of `split31`, the fifteen
# days of `topics32` and those of the connectors of `histoire`, written before the start (web/e2e/serve.sh does the same).
(cd "$root" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false nice -n 10 go build -trimpath -o "$work/seed" ./web/e2e/seed) || { echo "la construction de web/e2e/seed a échoué" >&2; exit 1; }
"$work/seed" -data "$work/data" -cluster "" -timeline "" -lost perdu -connect histoire -split split31 -topics32 topics32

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
