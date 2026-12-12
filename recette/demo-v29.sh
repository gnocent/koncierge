#!/usr/bin/env bash
# Starts the demo of the v29 (the six lots A1, B2a, C1a, D1, I1 and I2): one server on simulated clusters, neither Kafka nor Docker, with
# the configuration recette/demo-v29.yaml (the clusters of the demo, the alerts and their channel) followed by the 40 clusters of
# recette/demo-v29-accueil.yaml (the fleet home of the lot A1), whose `perdu` has a history written before the start by web/e2e/seed
# -lost (as web/e2e/serve.sh does). Nothing is real: one local account, ops (operator of every cluster), with the password
# demo-v29-pass, printed at the end.
# The binary is built from this worktree with its web interface rebuilt in a working copy under /tmp (web/dist of the repository is
# versioned and is not touched), so that the demo shows the code as it is, on its own port and in its own folders.
# KONCIERGE_PORT is the port (8129 by default, never 8100), KONCIERGE_HOST the address put in the links (localhost), KONCIERGE_WORK
# the working folder of the server and KONCIERGE_BUILD the one of the build (both under /tmp/koncierge-demo-v29, removed at the end
# unless the demo failed: they are kept then for the enquiry), KONCIERGE_BIN a binary to run instead of building one.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)
port=${KONCIERGE_PORT:-8129}
host=${KONCIERGE_HOST:-localhost}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-v29}
build=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v29-build}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
pw=demo-v29-pass # simulated data only
from=$(($(date +%s) * 1000 - 3600000)) # the messages of the last hour, for the link of the cluster lent
export PATH="$PATH:/usr/local/go/bin"

cat << BLOC
Démo v29, lots A1, B2a, C1a, D1, I1 et I2. Ce qui change :
  - l'accueil range la flotte du plus malade au plus sain (risques à venir, résorptions, prochaines actions) et distingue le cluster perdu du jamais joint ;
    la santé de Koncierge (pastille et page) dit s'il arrive à surveiller, et quel droit lui manque ;
  - les alertes se groupent par type au-delà de 8, ont un statut (vue, prise en charge), un canal paramétré avec son échec ; un groupe a ses gestes
    (verdict, saut d'offsets) et les messages se lisent avec une progression par partition ;
  - les captures et le journal gardent leur histoire au-delà de la rétention des détails (archive des événements).
À regarder, dans l'ordre (attendre environ une minute après le démarrage : le mémo de l'accueil et les alertes viennent au premier passage) :
  1. l'accueil, $link/ : « le plus malade d'abord », flotte (préréglage fleet), perdu (injoignable, avec un passé) et jamais (jamais joint), le dépliant d'une tuile ;
  2. la santé, $link/koncierge/health : la pastille en haut, puis la grille ; refuse dit le droit qui manque (Describe sur les groupes), pas une panne de collecte ;
  3. les alertes, $link/c/alertes/alerts : plus de 8 alertes groupées par type, « Tout déplier », la prise en charge d'un type, le canal webhook en échec (adresse fermée) ;
  4. un groupe de gestes, $link/c/gestes/g/billing-sink/t/orders?view=partitions : le verdict désigne la partition 19, puis le saut (aperçu seulement) ;
  5. les messages du cluster lent, $link/c/lent/t/clickstream?tab=messages&partition=all&from=$from&key=k-999
     (clé rare : Lire, la progression par partition, puis « Arrêter et garder ») ;
  6. le journal, $link/c/lent/journal : la lecture de l'étape 5 (messages.read) et son arrêt y sont inscrits, avec qui, quand et ce qui a été parcouru.
Non montré : les deux répertoires de logs de I2 (aucun préréglage ne les expose : seuls les tests Go les posent).

BLOC

if [ "$port" = 8100 ]; then
	echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2
	exit 1
fi
for dir in "$work" "$build"; do
	case "$dir" in
		*..*) echo "$dir : pas de « .. » dans les dossiers de travail" >&2; exit 1 ;;
		/tmp/koncierge-demo-v29*) ;;
		*) echo "$dir : les dossiers de travail doivent être sous /tmp/koncierge-demo-v29 (le script les supprime)" >&2; exit 1 ;;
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
	if [ -e "$build" ] && [ -n "$(ls -A "$build" 2> /dev/null)" ] && [ ! -e "$build/.demo-v29-build" ]; then
		echo "$build existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_BUILD" >&2
		trap - EXIT
		exit 1
	fi
	command -v npm > /dev/null || { echo "npm est nécessaire (ou KONCIERGE_BIN)" >&2; exit 1; }
	rm -rf "$build"
	mkdir -p "$build/src"
	touch "$build/.demo-v29-build"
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

# The configuration: the demo's, then the clusters of the home of the fleet (the keys before their `clusters:` line are not repeated).
config=$work/koncierge.yaml
{
	sed -e "s/0.0.0.0:8129/0.0.0.0:$port/" -e "s#/tmp/koncierge-demo-v29#$work#" -e "s#http://localhost:8129#$link#" recette/demo-v29.yaml
	sed '1,/^clusters:/d' recette/demo-v29-accueil.yaml
} > "$config"
dup=$(grep -o '{id: [a-z0-9-]*' "$config" | sort | uniq -d || true)
[ -z "$dup" ] || { echo "des clusters portent le même id : $dup" >&2; exit 1; }

# The history of `perdu`, written before the start: unreachable (a closed address) but not never joined (web/e2e/serve.sh does the same).
(cd "$root" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false nice -n 10 go build -trimpath -o "$work/seed" ./web/e2e/seed) || { echo "la construction de web/e2e/seed a échoué" >&2; exit 1; }
"$work/seed" -data "$work/data" -cluster "" -timeline "" -lost perdu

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
