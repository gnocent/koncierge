#!/usr/bin/env bash
# Starts the demo of the presentation video: one server on four simulated clusters of a fictional shop (kafka-prod-par1, kafka-prod-ams1,
# kafka-staging-01, kafka-analytics-01), neither Kafka nor Docker, with the configuration recette/demo-video.yaml. The clusters replay 15 days
# (sim_replay 360h) at start and then run live; the same cases fall on the same days each time. The script
# waits for the end of the replay, then prints the address, the account and the time it took. Nothing is real: one local account, ops
# (operator of every cluster and super administrator), with the password demo-video-pass.
# KONCIERGE_ASSISTANT_KEY_FILE (a file holding a key of OpenRouter) turns the assistant on: Qwen 4 35B, with Mistral 5 Nano and
# DeepSeek V4.1 1214 to choose in the panel (KONCIERGE_ASSISTANT_MODEL: that model alone). It sends the simulated data of the demo to OpenRouter.
# KONCIERGE_PORT is the port (8150 by default, never 8100), KONCIERGE_HOST the address put in the links (localhost), KONCIERGE_WORK and KONCIERGE_BUILD the folders (under /tmp/koncierge-demo-video, removed at the
# end unless the demo failed), KONCIERGE_BIN a binary to run instead of building one. Ctrl-C (or a TERM to the script) stops the demo.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)
port=${KONCIERGE_PORT:-8150}
host=${KONCIERGE_HOST:-localhost}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-video}
build=${KONCIERGE_BUILD:-/tmp/koncierge-demo-video-build}
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
pw=demo-video-pass # simulated data only
export PATH="$PATH:/usr/local/go/bin"

if [ "$port" = 8100 ]; then
	echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2
	exit 1
fi
for dir in "$work" "$build"; do
	case "$dir" in
		*..*) echo "$dir : pas de « .. » dans les dossiers de travail" >&2; exit 1 ;;
		/tmp/koncierge-demo-video*) ;;
		*) echo "$dir : les dossiers de travail doivent être sous /tmp/koncierge-demo-video (le script les supprime)" >&2; exit 1 ;;
	esac
done
# The two folders are the script's to remove: neither may be, or hold, the other.
case "$work/" in "$build/"*) work_in_build=1 ;; *) work_in_build=0 ;; esac
case "$build/" in "$work/"*) build_in_work=1 ;; *) build_in_work=0 ;; esac
if ((work_in_build || build_in_work)); then
	echo "KONCIERGE_WORK et KONCIERGE_BUILD doivent être deux dossiers distincts, aucun dans l'autre" >&2
	exit 1
fi
for tool in curl jq git tar go; do
	command -v "$tool" > /dev/null || { echo "$tool est nécessaire" >&2; exit 1; }
done
if (exec 3<> "/dev/tcp/127.0.0.1/$port") 2> /dev/null; then
	echo "le port $port est déjà pris par un autre programme : le libérer, ou régler KONCIERGE_PORT" >&2
	exit 1
fi

server=""
good=0
laid=0
cleanup() {
	trap - EXIT
	[ -z "$server" ] || { kill "$server" 2> /dev/null || true; wait "$server" 2> /dev/null || true; }
	# $build is removed only when this run laid its marker in it (not with KONCIERGE_BIN, which builds nothing).
	local drop=("$work")
	((laid)) && [ -e "$build/.demo-video-build" ] && drop+=("$build")
	if ((good)); then rm -rf "${drop[@]}"; else echo "gardé pour l'enquête : ${drop[*]}" >&2; fi
}
trap cleanup EXIT
trap 'good=1; exit 0' INT TERM

bin=${KONCIERGE_BIN:-}
if [ -z "$bin" ]; then
	# What the script removes is its own.
	if [ -e "$build" ] && [ -n "$(ls -A "$build" 2> /dev/null)" ] && [ ! -e "$build/.demo-video-build" ]; then
		echo "$build existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_BUILD" >&2
		trap - EXIT
		exit 1
	fi
	command -v npm > /dev/null || { echo "npm est nécessaire (ou KONCIERGE_BIN)" >&2; exit 1; }
	rm -rf "$build"
	mkdir -p "$build/src"
	touch "$build/.demo-video-build"
	laid=1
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

config=$work/koncierge.yaml
sed -e "s/0.0.0.0:8150/0.0.0.0:$port/" -e "s/sim_speed: 3000/sim_speed: ${KONCIERGE_SIM_SPEED:-3000}/" -e "s#/tmp/koncierge-demo-video#$work#" recette/demo-video.yaml > "$config"
if [ -n "${KONCIERGE_ASSISTANT_KEY_FILE:-}" ]; then
	[ -s "$KONCIERGE_ASSISTANT_KEY_FILE" ] || { echo "$KONCIERGE_ASSISTANT_KEY_FILE est vide ou absent" >&2; exit 1; }
	keyfile=$(realpath -- "$KONCIERGE_ASSISTANT_KEY_FILE")
	printf 'assistant:\n  url: https://openrouter.ai/api/v1\n  model: %s\n  api_key_file: "%s"\n  timeout: 3m\n  alert_comments: 5\n  language: fr\n' \
		"${KONCIERGE_ASSISTANT_MODEL:-qwen/qwen4-35b-a3b}" "$keyfile" >> "$config"
	[ -n "${KONCIERGE_ASSISTANT_MODEL:-}" ] || cat >> "$config" <<-'YAML'
		  label: Qwen 4 35B A3B
		  models:
		    - {name: mistralai/mistral-5-nano, label: Mistral 5 Nano}
		    - {name: deepseek/deepseek-v4.1-flash-1214, label: DeepSeek V4.1 1214}
	YAML
	# KONCIERGE_TRANSCRIPTION_URL (a server compatible with OpenAI, speaches for one) turns the dictation on, with the model
	# KONCIERGE_TRANSCRIPTION_MODEL (large-v3-turbo by default: the right words, some 20 s for a sentence on a CPU).
	# KONCIERGE_TRANSCRIPTION_KEY_FILE is the key of a hosted server: with https://openrouter.ai/api/v1 and
	# openai/whisper-large-v3-turbo, a sentence takes a second, and the voice dictated leaves the machine.
	if [ -n "${KONCIERGE_TRANSCRIPTION_URL:-}" ]; then
		printf '  transcription:\n    url: %s\n    model: %s\n    language: fr\n' \
			"$KONCIERGE_TRANSCRIPTION_URL" "${KONCIERGE_TRANSCRIPTION_MODEL:-deepdml/faster-whisper-large-v3-turbo-ct2}" >> "$config"
		if [ -n "${KONCIERGE_TRANSCRIPTION_KEY_FILE:-}" ]; then
			[ -s "$KONCIERGE_TRANSCRIPTION_KEY_FILE" ] || { echo "$KONCIERGE_TRANSCRIPTION_KEY_FILE est vide ou absent" >&2; exit 1; }
			printf '    api_key_file: "%s"\n' "$(realpath -- "$KONCIERGE_TRANSCRIPTION_KEY_FILE")" >> "$config"
		fi
	fi
fi

KONCIERGE_PASSWORD=$pw "$bin" user add ops -role operator -config "$config" > /dev/null
started=$SECONDS
"$bin" serve -config "$config" > "$log" 2>&1 &
server=$!
for _ in $(seq 1 120); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge s'est arrêté, voir $log" >&2; exit 1; }
	curl -sf "$base/healthz" > /dev/null && break
	sleep 0.5
done
curl -sf "$base/healthz" > /dev/null || { echo "koncierge ne répond pas, voir $log" >&2; exit 1; }
jar=$work/cookies
login() {
	jq -n --arg n ops --arg p "$pw" '{name: $n, password: $p}' |
		curl -sf -o /dev/null -c "$jar" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login"
}
login || { echo "ops n'a pas pu se connecter, voir $log" >&2; exit 1; }

# The end of the replay: the four clusters have caught up when the end of their series is no older than two minutes (the probe is the
# last reading of the disks of each cluster, as the list of the clusters says it).
echo "rattrapage des 15 jours simulés en cours..."
caught() {
	local now
	now=$(( $(date +%s) * 1000 ))
	curl -sf -b "$jar" "$api/clusters" 2> /dev/null |
		jq -e --argjson now "$now" '(.items | length) == 4 and ([.items[] | ([.disk_percents[]?.at] | max // 0) | select($now - . > 120000)] | length == 0)' > /dev/null 2>&1
}
for _ in $(seq 1 1800); do
	kill -0 "$server" 2> /dev/null || { echo "koncierge s'est arrêté, voir $log" >&2; exit 1; }
	caught && break
	sleep 1
done
caught || { echo "le rattrapage n'est pas fini après 30 minutes, voir $log" >&2; exit 1; }
# Two notes written by ops, as an operator would write them, for the lane of the notes of the events of the board: one on the cluster,
# two days ago, and a change declared on broker 7, eight days ago (the day it came back). A failure is said and does not stop the demo.
csrf=$(curl -sf -b "$jar" "$api/session" | jq -r '.csrf // empty') # a write asks for the token of the session
note() { # nature scope name hours-ago text
	jq -n --arg nature "$1" --arg scope "$2" --arg name "$3" --argjson from "$(( ($(date +%s) - $4 * 3600) * 1000 ))" --arg text "$5" \
		'{nature: $nature, scope: $scope, name: $name, from: $from, to: 0, text: $text}' |
		curl -sf -o /dev/null -b "$jar" -X POST -H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' -d @- \
			"$api/clusters/kafka-prod-par1/annotations" || echo "note non posée ($2 $3), voir $log" >&2
}
note note cluster "" 48 "Fenêtre de maintenance réseau de la baie B, sans effet attendu sur les brokers."
note change broker 7 206 "Disque de données remplacé avant le retour du broker."
echo "prêt : $link (compte ops, mot de passe $pw ; données simulées, rien de réel). Rattrapage : $((SECONDS - started)) s. Ctrl-C arrête la démo et supprime $work."
wait "$server" || true
echo "koncierge s'est arrêté, voir $log" >&2
exit 1
