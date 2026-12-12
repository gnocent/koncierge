#!/usr/bin/env bash
# Starts the demo of the v33 (the lots R33, B3c, D3c, E4, C4a, D4a, F3a and J1a): one server on simulated
# clusters, neither Kafka nor Docker, with the configuration recette/demo-v33.yaml (the clusters of the demo of each lot) followed by the
# clusters of the home of the fleet of the v29 (recette/demo-v29-accueil.yaml). The history of `perdu`, `split31`, `topics32`, `histoire`,
# `clients` (ten days of readings of the clients of four groups) and `chronique` (the cases of the chronicle) is written before the start by
# web/e2e/seed, as web/e2e/serve.sh does. The channels of the alerts reach recette/canaux-local, a receiver started here on 127.0.0.1 (a
# webhook and a mail relay) that writes what it receives in $work/canaux.jsonl: nothing leaves the machine. After the start, the script writes
# through the API of the server, on the simulated cluster `atelier`, a topic of messages, a group and two saved readings (the lot C4a), and a
# draft of a composed message with the photo of a topic, of a group and of a broker (the lot J1a), read once (its preview) and sent to the relay.
# Nothing is real: one local account, ops (operator of every cluster and super administrator), with the password demo-v33-pass.
# KONCIERGE_FLEET is the number of clusters of the home of the v29 to keep (20 by default, 40 at most), KONCIERGE_PORT the port (8134 by
# default, never 8100), KONCIERGE_HOST the address put in the links (localhost), KONCIERGE_WORK and KONCIERGE_BUILD the folders (under
# /tmp/koncierge-demo-v33, removed at the end unless the demo failed), KONCIERGE_BIN a binary to run instead of building one.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)
port=${KONCIERGE_PORT:-8134}
host=${KONCIERGE_HOST:-localhost}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-v33}
build=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v33-build}
fleet=${KONCIERGE_FLEET:-20}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
pw=demo-v33-pass # simulated data only
hook_port=${KONCIERGE_HOOK_PORT:-18135}
smtp_port=${KONCIERGE_SMTP_PORT:-18136}
topic=commandes.v33
group=traitement-v33
export PATH="$PATH:/usr/local/go/bin"

[[ "$fleet" =~ ^[0-9]+$ ]] && [ "$fleet" -ge 3 ] && [ "$fleet" -le 40 ] || { echo "KONCIERGE_FLEET : un nombre de 3 à 40 (reçu : $fleet)" >&2; exit 1; }

cat << BLOC
Démo v33 (compte ops, mot de passe $pw). Attendre environ deux minutes après le démarrage : la panne du rack de « racine » vient à la
soixantième seconde, et les messages d'alerte arrivent dans $work/canaux.jsonl peu après.
  1. R33, les restes de la v32 : on compare les plugins de deux Connect, on voit quand un Connect déclare ses propres topics, et on annule une
     réassignation en cours.
     $link/c/parc/connect?connect=main&health=main  $link/c/declare/connect?connect=main&health=main  $link/c/annule/moves
  2. B3c, les clients : un groupe dit quels clients sont nouveaux ou ont disparu, et depuis quand chaque adresse tient ses partitions.
     $link/c/clients/g/checkout-api  $link/c/clients/g/report-builder?view=history&win=7d
  3. D3c, les canaux d'alerte : le webhook Mattermost a un plafond de 2 messages par heure ; la règle cpu-demo fait sonner (gravité warn) chaque
     broker de racine, donc le surplus est retenu et part en une synthèse à l'heure pleine (reçue dans $work/canaux.jsonl). Réglages d'alertes à droite.
     $link/c/racine/alerts
  4. E4, Kafka Streams : les applications, leurs instances, l'état de chacune et la restauration d'un état après la perte d'une instance.
     $link/c/streams33/streams  $link/c/streams33/streams/orders-enricher?win=6h  $link/c/streams33/streams/fraud-scoring-stream
  5. C4a, les messages : on compare deux messages, on analyse les clés d'une fenêtre (sur demande) et on rouvre une lecture enregistrée.
     $link/c/atelier/t/$topic?tab=messages&partition=0&around=1&group=$group  $link/c/atelier/t/$topic?tab=messages
  6. D4a, repères et Activité : une note posée sur une courbe, ce qui s'est passé autour d'un topic, et « juste avant » un moment donné
     (le lien « juste avant » est imprimé au démarrage, daté de la minute qui précède).
     $link/c/chronique/t/payments.orders?tab=curves&win=1h  $link/c/chronique/t/payments.orders?tab=activity&win=1h
  7. F3a, montée de version : onze brokers sont passés de 3.9 à 4.0, le douzième est resté (carte et historique des versions). Sur `demote`,
     la fiche d'un broker (« prêt à redémarrer ? ») permet de retirer ses leaders puis de les rendre.
     $link/c/upgrade/operations?block=versions  $link/c/demote/b/1
  8. J1a, courriers : un courrier composé de photos (topic, groupe, broker, alerte), relu puis envoyé au relais local (rien ne sort) ; le
     brouillon prêt est imprimé au démarrage, le journal des envois est dans la feuille Envoyés et les mails dans $work/canaux.jsonl.
     $link/courriers  $link/c/racine/alerts
L'accueil ($link/) porte les clusters des lots et $fleet clusters de l'accueil de la flotte.

BLOC

if [ "$port" = 8100 ]; then
	echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2
	exit 1
fi
for dir in "$work" "$build"; do
	case "$dir" in
		*..*) echo "$dir : pas de « .. » dans les dossiers de travail" >&2; exit 1 ;;
		/tmp/koncierge-demo-v33*) ;;
		*) echo "$dir : les dossiers de travail doivent être sous /tmp/koncierge-demo-v33 (le script les supprime)" >&2; exit 1 ;;
	esac
done
for tool in curl jq git tar go; do
	command -v "$tool" > /dev/null || { echo "$tool est nécessaire" >&2; exit 1; }
done
if (exec 3<> "/dev/tcp/127.0.0.1/$port") 2> /dev/null; then
	echo "le port $port est déjà pris par un autre programme : le libérer, ou régler KONCIERGE_PORT" >&2
	exit 1
fi
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base répond déjà : arrêter ce serveur d'abord (ou régler KONCIERGE_PORT)" >&2
	exit 1
fi

server=""
receiver=""
good=0
cleanup() {
	trap - EXIT
	[ -z "$server" ] || { kill "$server" 2> /dev/null || true; wait "$server" 2> /dev/null || true; }
	[ -z "$receiver" ] || { kill "$receiver" 2> /dev/null || true; wait "$receiver" 2> /dev/null || true; }
	if ((good)); then rm -rf "$work" "$build"; else echo "gardé pour l'enquête : $work et $build" >&2; fi
}
trap cleanup EXIT
trap 'good=1; exit 0' INT TERM

bin=${KONCIERGE_BIN:-}
if [ -z "$bin" ]; then
	# What the script removes is its own.
	if [ -e "$build" ] && [ -n "$(ls -A "$build" 2> /dev/null)" ] && [ ! -e "$build/.demo-v33-build" ]; then
		echo "$build existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_BUILD" >&2
		trap - EXIT
		exit 1
	fi
	command -v npm > /dev/null || { echo "npm est nécessaire (ou KONCIERGE_BIN)" >&2; exit 1; }
	rm -rf "$build"
	mkdir -p "$build/src"
	touch "$build/.demo-v33-build"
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
	sed -e "s/0.0.0.0:8133/0.0.0.0:$port/" -e "s#/tmp/koncierge-demo-v33#$work#" -e "s#http://localhost:8133#$link#" -e "s#127.0.0.1:18133#127.0.0.1:$hook_port#" -e "s#127.0.0.1:18134#127.0.0.1:$smtp_port#" recette/demo-v33.yaml
	awk -v n="$fleet" 'seen && count < n { print; count++ } /^clusters:/ { seen = 1 }' recette/demo-v29-accueil.yaml
} > "$config"
# KONCIERGE_ASSISTANT_KEY_FILE (a file holding a key of OpenRouter) turns the assistant on, with KONCIERGE_ASSISTANT_MODEL (Qwen4 35B
# by default), Inkling 2 mini and Gemma 4 31B to compare; it sends the simulated data of the demo to OpenRouter, and spends on that key (5 comments on
# alerts an hour at most).
if [ -n "${KONCIERGE_ASSISTANT_KEY_FILE:-}" ]; then
	[ -s "$KONCIERGE_ASSISTANT_KEY_FILE" ] || { echo "$KONCIERGE_ASSISTANT_KEY_FILE est vide ou absent" >&2; exit 1; }
	printf 'assistant:\n  url: https://openrouter.ai/api/v1\n  model: %s\n  api_key_file: %s\n  timeout: 3m\n  alert_comments: 5\n  language: fr\n  models:\n    - {name: thinkingmachines/inkling-2-mini, label: Inkling 2 mini}\n    - {name: google/gemma-4-31b-it, label: Gemma 4 31B}\n' \
		"${KONCIERGE_ASSISTANT_MODEL:-qwen/qwen4-35b-a3b}" "$KONCIERGE_ASSISTANT_KEY_FILE" >> "$config"
fi
dup=$(grep -o '{id: [a-z0-9-]*' "$config" | sort | uniq -d || true)
[ -z "$dup" ] || { echo "des clusters portent le même id : $dup" >&2; exit 1; }

# The history of `perdu` (unreachable, a closed address, but not never joined), the day of the ends of the partitions of `split31`, the fifteen
# days of `topics32`, those of the connectors of `histoire` and the first reading of the versions of `upgrade`, written before the start (web/e2e/serve.sh does the same).
(cd "$root" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false nice -n 10 go build -trimpath -o "$work/seed" ./web/e2e/seed) || { echo "la construction de web/e2e/seed a échoué" >&2; exit 1; }
"$work/seed" -data "$work/data" -cluster "" -timeline "" -lost perdu -connect histoire -split split31 -topics32 topics32 -clients clients -chronicle chronique -upgrade upgrade

# The receiver of the channels (webhook and mail relay, 127.0.0.1 only), built from this worktree.
for p in "$hook_port" "$smtp_port"; do
	! (exec 3<> "/dev/tcp/127.0.0.1/$p") 2> /dev/null || { echo "le port $p répond déjà (KONCIERGE_HOOK_PORT, KONCIERGE_SMTP_PORT)" >&2; exit 1; }
done
(cd "$root" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false nice -n 10 go build -trimpath -o "$work/canaux-local" ./recette/canaux-local) || { echo "la construction de recette/canaux-local a échoué" >&2; exit 1; }
"$work/canaux-local" -http "127.0.0.1:$hook_port" -smtp "127.0.0.1:$smtp_port" -out "$work/canaux.jsonl" > "$work/canaux-local.log" 2>&1 &
receiver=$!

KONCIERGE_PASSWORD=$pw "$bin" user add ops -role operator -config "$config" > /dev/null

"$bin" serve -config "$config" > "$log" 2>&1 &
server=$!
for _ in $(seq 1 60); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge s'est arrêté, voir $log" >&2; exit 1; }
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge ne répond pas, voir $log" >&2; exit 1; }
jar=$work/cookies
jq -n --arg n ops --arg p "$pw" '{name: $n, password: $p}' |
	curl -sf -o /dev/null -c "$jar" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login" ||
	{ echo "ops n'a pas pu se connecter, voir $log" >&2; exit 1; }
csrf=$(curl -sf -b "$jar" "$api/session" | jq -r '.csrf // empty')

# C4a: a topic of messages in two shapes, a group read up to the second message, two saved readings, all written through the API on the
# simulated `atelier` (an action is planned, then executed, as the interface does).
call() { # method path [json]
	local data=()
	[ -z "${3:-}" ] || data=(-H 'Content-Type: application/json' -d "$3")
	curl -sf -b "$jar" -X "$1" -H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $csrf" "${data[@]}" "$api$2"
}
act() { # json of the action
	local plan
	plan=$(call POST /clusters/atelier/actions/plan "$1") || return 1
	call POST /clusters/atelier/actions/execute "$(jq -c --argjson p "$plan" '. + {fingerprint: $p.fingerprint, confirm: $p.confirm, execution_token: $p.execution_token}' <<< "$1")" > /dev/null
}
if act "$(jq -nc --arg t "$topic" '{kind: "topic.create", topic: $t, partitions: 3, replication: 3}')"; then
	for i in $(seq 0 11); do
		if ((i % 3 == 2)); then v="{\"n\":$i,\"montant\":\"$((i * 10)).50\",\"devise\":\"EUR\",\"remise\":{\"taux\":5}}"; else v="{\"n\":$i,\"montant\":$((i * 10)),\"devise\":\"EUR\"}"; fi
		act "$(jq -nc --arg t "$topic" --argjson p $((i % 3)) --arg k "client-$((i % 2))" --arg v "$v" '{kind: "message.produce", topic: $t, partition: $p, key: $k, value: $v}')" || echo "message $i non écrit" >&2
	done
	act "$(jq -nc --arg g "$group" --arg t "$topic" '{kind: "offsets.reset", group: $g, to: "1", topics: [$t], only: [0], force: true}')" || echo "groupe $group non écrit" >&2
	call POST "/clusters/atelier/topics/$topic/messages/readings" '{"name":"Erreurs du client 1","spec":{"mode":"last","partition":0,"window":{"last":50},"filters":{"key":"client-1"}}}' > /dev/null || echo "lecture enregistrée 1 non écrite" >&2
	call POST "/clusters/atelier/topics/$topic/messages/readings" '{"name":"Tout depuis 24 h","shared":true,"spec":{"mode":"date","partition":"all","window":{"from_span":"-PT24H"}}}' > /dev/null || echo "lecture enregistrée 2 non écrite" >&2
else
	echo "le topic $topic n'a pas pu être créé sur atelier : les liens C4a seront vides" >&2
fi

# J1a: two drafts of a composed message on `atelier`, the photos read from the cluster through the API (never written by hand). The first, the
# photo of the topic, is read (the preview) and sent to the team paiement through the local relay: the journal of the sends and canaux.jsonl
# hold it. The second, the photos of the topic, of the group and of broker 1, is left unsent for the one who looks at the demo.
photo() { # kind object title link jq-filter-of-lines read-path
	local d
	d=$(call GET "/clusters/atelier/$6") || return 1
	jq -nc --arg k "$1" --arg o "$2" --arg t "$3" --arg l "$4" --argjson d "$d" --argjson at "$(date +%s%3N)" "{kind: \$k, clusters: [\"atelier\"], object: \$o, at: \$d.at, title: \$t, lines: (\$d | $5), link: \$l}"
}
f_topic='[(.summary | "\(.partitions) partitions, facteur \(.replication), \(.messages_approx) messages, équipe \(.team)")]'
f_group='[(.summary | "état \(.state), \(.members) membre, retard \(.lag) messages, équipe \(.team)")]'
f_broker='["machine \(.host), rack \(.rack), \(.leaders) leaders, \(.out_of_isr) réplique(s) hors ISR"]'
draft() { # json of the first photo, then more photos on the command line
	local id
	id=$(call POST /messages/drafts '{"lang":"fr","template":""}' | jq -r '.id // empty') || return 1
	for ph in "$@"; do call POST "/messages/drafts/$id/pieces" "$ph" > /dev/null || echo "photo non ajoutée au brouillon $id" >&2; done
	echo "$id"
}
p_topic=$(photo topic "$topic" "Topic $topic" "/c/atelier/t/$topic" "$f_topic" "topics/$topic") || p_topic=""
p_group=$(photo group "$group" "Groupe $group" "/c/atelier/g/$group" "$f_group" "groups/$group") || p_group=""
p_broker=$(photo broker 1 "Broker 1" "/c/atelier/b/1" "$f_broker" "brokers/1") || p_broker=""
if [ -n "$p_topic" ] && [ -n "$p_group" ] && [ -n "$p_broker" ]; then
	sent=$(draft "$p_topic") || sent=""
	if [ -n "$sent" ]; then
		rev=$(call GET "/messages/drafts/$sent" | jq -r .rev)
		call PUT "/messages/drafts/$sent" "$(jq -nc --argjson r "$rev" '{subject: "Commandes : lecture de la matinée", channels: ["team:paiement:mail"], rev: $r}')" > /dev/null || echo "sujet du courrier non écrit" >&2
		tok=$(call POST "/messages/drafts/$sent/preview" '{}' | jq -r '.token // empty')
		[ -n "$tok" ] && call POST "/messages/drafts/$sent/send" "$(jq -nc --arg t "$tok" '{token: $t}')" > /dev/null || echo "le courrier de démonstration n'est pas parti" >&2
	fi
	open=$(draft "$p_topic" "$p_group" "$p_broker") || open=""
	[ -z "$open" ] || echo "J1a, un brouillon à relire puis envoyer (trois photos) : $link/courriers?draft=$open ; le courrier déjà parti : $link/courriers"
else
	echo "J1a : les photos n'ont pas pu être lues sur atelier" >&2
fi

before=$(( $(date +%s%3N) - 60000 ))
echo "D4a, juste avant (la minute passée) : $link/c/chronique/t/payments.orders?tab=activity&win=1h&before=$before"
echo "Ce que les canaux reçoivent : $work/canaux.jsonl"
echo "prêt : $link (compte ops, mot de passe $pw ; données simulées, rien de réel). Ctrl-C arrête la démo et supprime $work."
wait "$server" || true
echo "koncierge s'est arrêté, voir $log" >&2
exit 1
