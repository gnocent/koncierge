#!/usr/bin/env bash
# Starts the demo of the v27, « settings in the database and super administrator » (recette/demo-v27.yaml): two simulated
# clusters (atelier, lyon), local accounts, no directory. The YAML is a complete configuration « of before »: the first start
# imports its sections (clusters, teams, masking, alerts) into the database as version 1, and from then on the file only keeps
# the bootstrap (server, auth, with auth.super_admins and server.secrets_dir). The script then prepares, through the API and as the
# super administrator, a few versions so that the history is not empty: a team added (applied hot), an alert threshold changed
# (hot too), a cluster renamed (waits for a restart: the banner « redémarrage demandé »).
# Accounts (local, one fixed password, demo-v27-pass, simulated data and no real secret): super (super administrator), ops
# (operator, same role as super but not the flag: the settings are « introuvable » for it) and lecteur (reader).
# The folder of the secrets, $KONCIERGE_WORK/secrets, holds fake files: hash.key (masking), lyon.pw (the cluster lyon), nouveau.pw
# (for the cluster that the visitor adds). It needs neither Kafka nor Docker. The binary is built from this worktree with its web
# interface rebuilt in a working copy under /tmp (web/dist of the repository is versioned and is not touched), unless
# KONCIERGE_BIN names a binary.
# KONCIERGE_PORT is the port (8127 by default, never 8100), KONCIERGE_HOST the address put in the links (localhost),
# KONCIERGE_WORK the working folder of the server and KONCIERGE_BUILD the one of the build (both under /tmp).
# `touch $KONCIERGE_WORK/redemarrer` restarts the server (the demo has no restart button, and a version that waits for one is
# seen to be applied, or refused). The server stops with this script.
# KONCIERGE_DEMO_SCENARIO plays one of the two cases that restart the server, to be run alone:
#   - repli: a version is saved whose file of a secret is then removed; the server restarts on the version before and says
#     « la version N a été refusée »;
#   - degrade: no version of the settings holds any more (the file of the secret that all of them name is removed): the degraded
#     mode, the messages closed, repaired by an import. The cluster atelier carries a secret written in the file (a value that is
#     not one), so that the file keeps the section clusters: the only way it is still loaded when the settings are not, and the
#     messages answer 503 masking_unavailable instead of « unknown cluster ».
# With KONCIERGE_DEMO_CHECK=1 the script proves by HTTP what the demo says it shows, says one verdict per line (ok, or ÉCHEC with
# what was asked, what came back and what was expected), plays the two scenarios one after the other, stops the server, removes its
# folders and exits 1 if a line is red.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$(pwd)
port=${KONCIERGE_PORT:-8127}
host=${KONCIERGE_HOST:-localhost}
work=${KONCIERGE_WORK:-/tmp/koncierge-demo-v27}
build=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v27-build}
scenario=${KONCIERGE_DEMO_SCENARIO:-}
check=${KONCIERGE_DEMO_CHECK:-}
pass=demo-v27-pass # simulated data only: one easy password for every account
if ! [[ "$port" =~ ^[0-9]+$ ]]; then echo "KONCIERGE_PORT doit être un nombre" >&2; exit 1; fi
if [ "$port" = 8100 ]; then echo "le port 8100 est celui de Koncierge : choisir un autre KONCIERGE_PORT" >&2; exit 1; fi
case "$scenario" in
	"" | repli | degrade) ;;
	*) echo "KONCIERGE_DEMO_SCENARIO : repli ou degrade" >&2; exit 1 ;;
esac
for tool in curl jq git tar; do
	command -v "$tool" > /dev/null || { echo "$tool est nécessaire" >&2; exit 1; }
done
base=http://127.0.0.1:$port
link=http://$host:$port
api=$base/api/v1
# Never read another server's answers as the demo's.
if curl -sf "$base/healthz" > /dev/null; then
	echo "$base répond déjà : arrêter ce serveur d'abord (ou régler KONCIERGE_PORT)" >&2
	exit 1
fi
# What the script removes is its own.
for d in "$work" "$build"; do
	if [ -e "$d" ] && [ -n "$(ls -A "$d" 2> /dev/null)" ] && [ ! -e "$d/.demo-v27" ]; then
		echo "$d existe et n'est pas le dossier d'une démo précédente : le supprimer, ou régler KONCIERGE_WORK et KONCIERGE_BUILD" >&2
		exit 1
	fi
done
jars=$(mktemp -d /tmp/koncierge-demo-v27-jars.XXXXXX)
log=$work.log
server=""
cleanup() {
	trap - EXIT
	stop_server
	rm -rf "$jars" "$build"
	[ "$check" != 1 ] || rm -rf "$work" "$log"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

# --- The binary --------------------------------------------------------------------------------------------------------------
bin=${KONCIERGE_BIN:-}
if [ -z "$bin" ]; then
	export PATH="$PATH:/usr/local/go/bin"
	command -v go > /dev/null && command -v npm > /dev/null || { echo "go et npm sont nécessaires (ou KONCIERGE_BIN)" >&2; exit 1; }
	rm -rf "$build"
	mkdir -p "$build/src"
	touch "$build/.demo-v27"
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
		(cd "$build/src/web" && npm ci --ignore-scripts > "$build/npm.log" 2>&1) || { echo "npm ci a échoué, voir $build/npm.log" >&2; exit 1; }
	fi
	(cd "$build/src/web" && nice -n 10 npm run build > "$build/web.log" 2>&1) || { echo "la construction de l'interface a échoué, voir $build/web.log" >&2; exit 1; }
	echo "construction du binaire..."
	(cd "$build/src" && CGO_ENABLED=0 GOFLAGS=-buildvcs=false nice -n 10 go build -trimpath -o "$build/koncierge" ./cmd/koncierge) || { echo "la construction du binaire a échoué" >&2; exit 1; }
	bin=$build/koncierge
	echo "construit en $((SECONDS - built)) s"
fi

# --- The server and its calls ------------------------------------------------------------------------------------------------
alive() { kill -0 "$server" 2> /dev/null || { echo "koncierge s'est arrêté, voir $log" >&2; exit 1; }; }
stop_server() {
	[ -z "${server:-}" ] || { kill "$server" 2> /dev/null || true; wait "$server" 2> /dev/null || true; }
	server=""
}
login() {
	jq -n --arg n "$1" --arg p "$pass" '{name: $n, password: $p}' |
		curl -sf -c "$jars/$1" -X POST -H 'X-Requested-With: koncierge' -H 'Content-Type: application/json' -d @- "$api/login" > /dev/null ||
		{ echo "$1 n'a pas pu se connecter, voir $log" >&2; exit 1; }
}
start_server() {
	"$bin" serve -config "$config" >> "$log" 2>&1 &
	server=$!
	for _ in $(seq 1 80); do
		alive
		curl -sf "$base/healthz" > /dev/null && break
		sleep 0.5
	done
	curl -sf "$base/healthz" > /dev/null || { echo "koncierge ne répond pas, voir $log" >&2; exit 1; }
	for u in super ops lecteur; do login "$u"; done
}
restart_server() { stop_server; start_server; }

get() { curl -s -b "$jars/$1" "$api/$2"; } # account path
# A call that writes: the answer's HTTP status on the output, its body in $jars/last.json. Writes carry the header and the token that
# the server asks of a page.
call() { # account method path [body]
	local csrf
	csrf=$(get "$1" session | jq -r '.csrf // ""')
	curl -s -o "$jars/last.json" -w '%{http_code}' -b "$jars/$1" -X "$2" -H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $csrf" -H 'Content-Type: application/json' ${4:+-d "$4"} "$api/$3" || echo 000
}
last() { jq -r "$1" "$jars/last.json" 2> /dev/null; }
excerpt() { head -c "${1:-300}" "$jars/last.json" | tr '\n' ' '; }

# --- A fresh installation ---------------------------------------------------------------------------------------------------
# variant: normal, or inline (the cluster atelier carries a secret written in the file: see the header, scenario degrade).
fresh() {
	stop_server
	rm -rf "$work" "$log"
	mkdir -p "$work/secrets"
	touch "$work/.demo-v27"
	head -c 48 /dev/urandom | base64 -w0 > "$work/secrets/hash.key"
	echo "demo-lyon-pas-un-secret" > "$work/secrets/lyon.pw"
	echo "demo-nouveau-pas-un-secret" > "$work/secrets/nouveau.pw"
	chmod 600 "$work/secrets"/*
	config=$work/koncierge.yaml
	local bind=0.0.0.0
	[ "$check" != 1 ] || bind=127.0.0.1
	sed -e "s|^  listen: .*|  listen: $bind:$port|" -e "s|/tmp/koncierge-demo-v27|$work|g" recette/demo-v27.yaml > "$config"
	if [ "$1" = inline ]; then
		sed -i 's|^\(  - {id: atelier, .*\)}$|\1, sasl: {mechanism: PLAIN, username: demo, password: demo-inline-pas-un-secret}}|' "$config"
		grep -q 'password: demo-inline' "$config" || { echo "le cluster atelier n'a pas reçu son secret en ligne" >&2; exit 1; }
	fi
	# Super has the same role as ops: what sets it apart is the flag auth.super_admins (a name of the file), not a role.
	local u
	for u in "super operator" "ops operator" "lecteur reader"; do
		set -- $u
		KONCIERGE_PASSWORD=$pass "$bin" user add "$1" -role "$2" -config "$config" > /dev/null
	done
	start_server
}

# --- Settings: reading, writing ---------------------------------------------------------------------------------------------
sbase() { get super settings | jq -r '.saved'; }
stext() { printf '%s\n' "$(get super "settings/sections/$1" | jq -r '.text')"; } # a section, one line break at its end
# A write as super: the body of the call carries the version it works from and, for what confirms, the extra fields.
save() { # section text [extra JSON object]
	local x=${3:-}
	[ -n "$x" ] || x='{}'
	call super PUT "settings/sections/$1" "$(jq -n --argjson b "$(sbase)" --arg t "$2" --argjson x "$x" '{base_version: $b, text: $t, comment: "démo v27"} + $x')"
}
rollback() { # version [extra JSON object]
	local x=${2:-}
	[ -n "$x" ] || x='{}'
	call super POST "settings/versions/$1/rollback" "$(jq -n --argjson b "$(sbase)" --argjson x "$x" '{base_version: $b, comment: "démo v27"} + $x')"
}
import() { # text [extra JSON object]
	local x=${2:-}
	[ -n "$x" ] || x='{}'
	call super POST settings/import "$(jq -n --argjson b "$(sbase)" --arg t "$1" --argjson x "$x" '{base_version: $b, text: $t, comment: "démo v27"} + $x')"
}
# What the screen does for a write that weakens a guard: a dry run says what, then the write confirms exactly that list
# (the boolean alone confirms nothing), with the current password when what is shown can send a secret elsewhere.
confirmation() { # the dry run is in $jars/last.json: the extra fields that confirm it
	jq -c --arg p "${1:-}" '{confirm_weaker: true, confirmed: [.weaker[]? | del(.unconfirmed)]} + (if $p == "" then {} else {current_password: $p} end)' "$jars/last.json"
}
save_confirmed() { # section text [current password]
	save "$1" "$2" '{"dry_run": true}' > /dev/null
	save "$1" "$2" "$(confirmation "${3:-}")"
}
must() { # label expected-code code
	[ "$3" = "$2" ] || { echo "$1 a échoué (HTTP $3, $2 attendu) : $(excerpt)" >&2; exit 1; }
}
export_to() { # file scope
	curl -s -b "$jars/super" -o "$1" "$api/settings/export?scope=$2"
}
# What a message of orders says of the masking: the paths that are masked in the first one, and the code when it is refused.
masked() { get ops "clusters/atelier/topics/orders/messages?partition=0&offset=0&limit=1" | jq -r '[.items[0].masked[]?.path] | sort | join(",")'; }

# The history that the demo leaves: a team (hot), a threshold (hot), a cluster renamed (waits for a restart).
prep() { # variant
	local t a c
	echo "préparation des versions, en super administrateur..."
	t=$(stext teams)$'\n'
	must "l'équipe plateforme" 200 "$(save teams "${t}  - name: plateforme
    topics: ['^(audit-log|hot-events|legacy-events)\$']
    groups: ['^platform-']
")"
	a=$(stext alerts)$'\n'
	must "le seuil des alertes" 200 "$(save alerts "${a/saturation_days: 7/saturation_days: 5}")"
	if [ "$1" != inline ]; then # with a secret written in the file the section clusters is the file's, and read only
		c=$(stext clusters)$'\n'
		must "le cluster renommé" 200 "$(save clusters "${c/name: Lyon/name: Lyon (site Est)}")"
	fi
	prep_last=$(sbase)
}

# --- The two scenarios ------------------------------------------------------------------------------------------------------
# repli: a restart first (the versions that wait are applied and confirmed: the one the start falls back to is the latest
# confirmed), then a version that names a file of a secret, the file removed, a restart that refuses that version.
repli_setup() {
	restart_server
	repli_good=$(sbase)
	echo "demo-repli-pas-un-secret" > "$work/secrets/repli.pw"
	local c
	c=$(stext clusters)$'\n'
	must "le cluster repli" 200 "$(save_confirmed clusters "${c}  - {id: repli, name: Repli, sim: small, sasl: {mechanism: PLAIN, username: demo, password_file: $work/secrets/repli.pw}}" "$pass")"
	repli_bad=$(sbase)
	rm -f "$work/secrets/repli.pw"
	restart_server
}
# degrade: the file that every version names is lost for good, and a key to replace it is made. The text that repairs is the settings as
# they are with the name of the new file; it is kept before the restart, while the settings can still be read as they were. Then a restart.
degrade_setup() {
	export_to "$work/reparation.yaml" settings
	head -c 48 /dev/urandom | base64 -w0 > "$work/secrets/hash-remplacement.key"
	chmod 600 "$work/secrets/hash-remplacement.key"
	sed -i "s|$work/secrets/hash.key|$work/secrets/hash-remplacement.key|" "$work/reparation.yaml"
	grep -q hash-remplacement "$work/reparation.yaml" || { echo "le texte de réparation ne nomme pas la clé de remplacement" >&2; exit 1; }
	rm -f "$work/secrets/hash.key"
	restart_server
}

# --- The checks -------------------------------------------------------------------------------------------------------------
n_ok=0 n_red=0
verdict() { # ok|red label detail
	if [ "$1" = ok ]; then
		echo "ok : $2 : $3"
		n_ok=$((n_ok + 1))
	else
		echo "ÉCHEC : $2 : $3"
		n_red=$((n_red + 1))
	fi
}
versions_count() { get super settings/versions?limit=200 | jq -r '.versions | length'; }
overview() { get super settings; }
cluster_ids() { get super clusters | jq -r '[.items[]?.id] | join(",")'; }
team_topics() { get ops clusters/atelier/teams | jq -r '[.items[]? | select(.name == "plateforme") | .topic_names[]?] | sort | join(",")'; }
# The answer of the last call, as a line: its status, its code, its section and its line.
said() { echo "$1 ($(last '.code // .status // "-"'), section $(last '.section // "-"'), ligne $(last '.line // 0'))"; }

checks_main() {
	local r c c1 c2 c3 c4 k1 k2 k3 k4 detail g t before after shown acct route p old new same scope secrets=$work/secrets

	# (1) the first start imported the file.
	r=$(get super settings/versions/1)
	detail=$(jq -r '.version | "version \(.id), source \(.source), confirmée \(.confirmed), sections \(.sections | join(","))"' <<< "$r" 2> /dev/null) || detail="illisible : ${r:0:200}"
	jq -e '.version.id == 1 and .version.source == "migration" and .version.confirmed == true and ((["clusters","teams","masking","alerts"] - .version.sections) | length == 0)' <<< "$r" > /dev/null 2>&1 && g=ok || g=red
	verdict "$g" "import du premier démarrage fait (version 1, source migration)" "$detail"

	# (2) the settings do not exist for who is not a super administrator, whatever the route.
	for acct in ops lecteur; do
		detail="" g=ok
		for route in "GET settings" "GET settings/versions" "GET settings/export" "PUT settings/sections/teams" "POST settings/import" "POST settings/versions/1/rollback"; do
			set -- $route
			c=$(call "$acct" "$1" "$2" '{}')
			detail+="$1 /$2 → $c ; "
			[ "$c" = 404 ] || g=red
		done
		verdict "$g" "404 pour $acct sur les routes des réglages" "${detail% ; }"
	done

	# (3) a team changes hot: same process, no restart, and the API of the teams says it at once.
	local pid=$server started alive=non applies tstate
	started=$(overview | jq -r '.started_with')
	t=$(stext teams)$'\n'
	before=$(team_topics)
	c=$(save teams "${t/|legacy-events/}")
	applies=$(last .applies) tstate=$(last '.sections_state[0].state')
	after=$(team_topics)
	{ kill -0 "$pid" 2> /dev/null && [ "$pid" = "$server" ]; } && alive=oui
	detail="PUT teams (legacy-events retiré de plateforme) → $c, applies $applies, état de la section $tstate (le redémarrage demandé de l'ensemble, $(overview | jq -r .restart_required), vient du cluster renommé, pas des équipes) ; topics de plateforme dans l'API des équipes : [$before] puis [$after] ; serveur démarré avec la version $started, même processus : $alive"
	{ [ "$c" = 200 ] && [ "$applies" = hot ] && [ "$tstate" = applied ] && [[ "$before" == *legacy-events* ]] && [[ "$after" != *legacy-events* ]] && [[ "$after" == *hot-events* ]] && [ "$alive" = oui ]; } && g=ok || g=red
	verdict "$g" "équipe appliquée à chaud (visible dans l'API des équipes sans redémarrage)" "$detail"

	# (4) a masking rule: refused without confirmation (the boolean alone confirms nothing), accepted with the list that was shown.
	t=$(stext masking)$'\n'
	local rule="${t}    - {name: pii-client, topics: ['orders'], fields: [value.customer], method: last-4, category: PII}
"
	before=$(masked)
	c1=$(save masking "$rule")
	k1=$(last '[.weaker[]? | "\(.kind) \(.detail)"] | join(", ")')
	c2=$(save masking "$rule" '{"confirm_weaker": true}')
	k2=$(last .code)
	save masking "$rule" '{"dry_run": true}' > /dev/null
	c3=$(save masking "$rule" "$(confirmation)")
	k3=$(last .applies)
	after=$(masked)
	detail="sans confirmation → $c1 (${k1:-aucun avertissement}) ; confirm_weaker sans la liste → $c2 ($k2) ; avec la liste montrée → $c3 (applies $k3) ; champs masqués d'un message d'orders : [$before] puis [$after]"
	{ [ "$c1" = 409 ] && [[ "$k1" == *masking_rule_added* ]] && [ "$c2" = 409 ] && [ "$k2" = confirm_weaker ] && [ "$c3" = 200 ] && [ "$k3" = hot ] && [[ "$before" != *value.customer* ]] && [[ "$after" == *value.customer* ]]; } && g=ok || g=red
	verdict "$g" "règle de masquage refusée sans confirmation, acceptée avec la liste confirmée, appliquée à chaud" "$detail"

	# (5) a cluster with a file of a secret: the confirmation AND the current password.
	c=$(stext clusters)$'\n'
	local nantes="${c}  - {id: nantes, name: Nantes, sim: small, sasl: {mechanism: PLAIN, username: demo, password_file: $secrets/nouveau.pw}}
"
	save clusters "$nantes" '{"dry_run": true}' > /dev/null
	shown=$(last '[.weaker[]? | "\(.kind) \(.detail)\(if .needs_password then " (mot de passe actuel exigé)" else "" end)"] | join(", ")')
	local conf
	conf=$(confirmation)
	c1=$(save clusters "$nantes")
	k1="$c1 $(last .code)"
	c2=$(save clusters "$nantes" "$conf")
	k2="$c2 $(last .code)"
	c3=$(save clusters "$nantes" "$(jq -c '. + {current_password: "mauvais-mot-de-passe"}' <<< "$conf")")
	k3="$c3 $(last .code)"
	c4=$(save clusters "$nantes" "$(jq -c --arg p "$pass" '. + {current_password: $p}' <<< "$conf")")
	k4="$c4 $(last .message)"
	detail="avertissement montré : $shown ; sans confirmation → $k1 ; confirmé sans mot de passe → $k2 ; mauvais mot de passe → $k3 ; bon mot de passe → $k4"
	{ [ "$c1" = 409 ] && [ "$c2" = 422 ] && [ "$c3" = 403 ] && [ "$c4" = 200 ]; } && g=ok || g=red
	verdict "$g" "cluster avec un fichier de secret refusé sans mot de passe, refusé avec un mauvais, accepté avec le bon" "$detail"
	r=$(overview)
	jq -e '.restart_required == true and (.pending | index("clusters"))' <<< "$r" > /dev/null 2>&1 && g=ok || g=red
	verdict "$g" "ce cluster attend le redémarrage (bandeau « redémarrage demandé »)" "restart_required $(jq -r .restart_required <<< "$r"), en attente : $(jq -r '.pending | join(",")' <<< "$r")"

	# (6) a path outside the folder of the secrets is refused, however it is written (a dry run: nothing would be saved).
	ln -sf /etc/hostname "$secrets/lien.pw"
	detail="" g=ok
	c=$(stext clusters)$'\n'
	for p in /etc/hostname "$secrets/../koncierge.yaml" "$secrets/lien.pw"; do
		c1=$(save clusters "${c}  - {id: hors, name: Hors, sim: small, sasl: {mechanism: PLAIN, username: demo, password_file: $p}}
" '{"dry_run": true}')
		detail+="${p#"$work"/} → $(said "$c1") ; "
		{ [ "$c1" = 422 ] && [ "$(last .code)" = invalid_settings ] && [ "$(last '.line // 0')" -gt 0 ]; } || g=red
	done
	rm -f "$secrets/lien.pw"
	verdict "$g" "chemin hors du dossier des secrets refusé (chemin absolu, « .. », lien symbolique)" "${detail% ; }"

	# (7) going back: a new version with the text of the old one, the history kept (the masking rule goes: it asks the confirmation).
	old=$prep_last
	before=$(versions_count)
	c1=$(rollback "$old")
	k1=$(last '[.weaker[]?.kind] | join(",")')
	rollback "$old" '{"dry_run": true}' > /dev/null
	c2=$(rollback "$old" "$(confirmation)")
	new=$(last .version.id)
	k2="version $new, source $(last .version.source), parent $(last .version.parent)"
	local src
	src=$(last .version.source)
	after=$(versions_count)
	same=non
	[ "$(get super "settings/versions/$new" | jq -r .yaml)" = "$(get super "settings/versions/$old" | jq -r .yaml)" ] && same=oui
	detail="retour à la version $old : sans confirmation → $c1 ($k1) ; confirmé → $c2 ($k2), texte identique à celui de la version $old : $same ; versions $before puis $after ; champs masqués d'un message d'orders : [$(masked)]"
	{ [ "$c1" = 409 ] && [ "$c2" = 200 ] && [ "$src" = rollback ] && [ "$same" = oui ] && [ "$after" = "$((before + 1))" ] && [[ "$(masked)" != *value.customer* ]]; } && g=ok || g=red
	verdict "$g" "retour arrière (version nouvelle, historique gardé, effet à chaud)" "$detail"

	# (8) export then import with nothing changed: nothing is saved.
	for scope in full settings; do
		export_to "$jars/export-$scope.yaml" "$scope"
		before=$(versions_count)
		c1=$(import "$(cat "$jars/export-$scope.yaml")" '{"dry_run": true}')
		k1="can_apply $(last .can_apply), changed [$(last '.changed | join(",")')]"
		local can=$(last .can_apply)
		c2=$(import "$(cat "$jars/export-$scope.yaml")")
		k2="$(last .status), $(last .message)"
		local st=$(last .status)
		after=$(versions_count)
		detail="export $scope ($(wc -c < "$jars/export-$scope.yaml") octets) : à blanc → $c1 ($k1) ; pour de bon → $c2 ($k2) ; versions $before puis $after"
		{ [ "$c1" = 200 ] && [ "$can" = true ] && [ "$c2" = 200 ] && [ "$st" = unchanged ] && [ "$before" = "$after" ]; } && g=ok || g=red
		verdict "$g" "export puis import à blanc sans changement (export $scope)" "$detail"
	done

	# (9) a YAML that is not one: refused, with its section and its line.
	c1=$(save teams "teams:
  - name: a
    topics: ['^a\$'
  - name: b
")
	detail="$(said "$c1") : $(last .error)"
	{ [ "$c1" = 422 ] && [ "$(last .code)" = invalid_settings ] && [ "$(last '.line // 0')" -gt 0 ]; } && g=ok || g=red
	verdict "$g" "YAML mal formé (crochet non fermé) refusé avec sa ligne" "$detail"
	c1=$(save teams "teams:
  - name: ventes
    topics: ['^(orders']
")
	detail="$(said "$c1") : $(last .error)"
	{ [ "$c1" = 422 ] && [ "$(last .code)" = invalid_settings ] && [ "$(last '.line // 0')" = 3 ]; } && g=ok || g=red
	verdict "$g" "expression régulière non fermée refusée avec sa ligne (la 3)" "$detail"

	# (10) no secret in what leaves: exports, texts of the versions, database, log. A control first: the search finds what is there.
	local texts=$jars/texts.txt found="" f s n
	: > "$texts"
	export_to "$jars/export-full.yaml" full
	export_to "$jars/export-settings.yaml" settings
	cat "$jars/export-full.yaml" "$jars/export-settings.yaml" >> "$texts"
	for n in $(get super "settings/versions?limit=200" | jq -r '.versions[].id'); do get super "settings/versions/$n" | jq -r .yaml >> "$texts"; done
	for f in hash.key lyon.pw nouveau.pw; do
		s=$(cat "$secrets/$f")
		grep -qF -- "$s" "$texts" && found+="$f dans les textes ; "
		grep -rqF -- "$s" "$work/data" && found+="$f dans la base ; "
		grep -qF -- "$s" "$log" && found+="$f dans le journal ; "
	done
	grep -rqF -- "$pass" "$work/data" "$log" "$texts" && found+="le mot de passe des comptes ; "
	if grep -rqF -- "plateforme" "$work/data" && grep -qF -- "password_file" "$texts"; then
		[ -z "$found" ] && g=ok || g=red
		verdict "$g" "aucun secret dans les exports, les textes des versions, la base et le journal" "$(wc -l < "$texts") lignes de texte ; 3 fichiers de secrets et le mot de passe des comptes cherchés ; trouvé : ${found:-rien} (contrôle : un mot de la base et un chemin de fichier sont bien retrouvés)"
	else
		verdict red "aucun secret dans les exports, les textes des versions, la base et le journal" "la recherche de contrôle ne retrouve pas ce qui est pourtant écrit : elle ne prouve rien"
	fi
}

# repli, after the main checks: the server restarts on the version before the one that is refused.
checks_repli() {
	local o c g detail
	repli_setup
	o=$(overview)
	detail="demandé : version refusée $repli_bad, version d'avant $repli_good ; reçu : enregistrée $(jq -r .saved <<< "$o"), en vigueur $(jq -r .applied <<< "$o"), fallback $(jq -c '.fallback | {applied, degraded, current_refused, refused: [.refused[]? | {version, section, line}]}' <<< "$o"), restart_required $(jq -r .restart_required <<< "$o"), masking_closed $(jq -r .masking_closed <<< "$o")"
	jq -e --argjson bad "$repli_bad" --argjson good "$repli_good" '.fallback.current_refused == true and .fallback.degraded == false and .fallback.applied == $good and .fallback.refused[0].version == $bad and .restart_required == false and .masking_closed == false' <<< "$o" > /dev/null 2>&1 && g=ok || g=red
	verdict "$g" "repli : version refusée, version d'avant en vigueur, aucun redémarrage demandé, masquage ouvert" "$detail"
	[[ "$(cluster_ids)" != *repli* && "$(cluster_ids)" == *atelier* ]] && g=ok || g=red
	verdict "$g" "repli : le cluster de la version refusée n'est pas chargé" "clusters chargés [$(cluster_ids)]"
	# Corrected: going back to the version in force replaces the refused one, and the next start holds.
	c=$(rollback "$repli_good")
	{ [ "$c" = 200 ] && [ "$(last .status)" = saved ]; } && g=ok || g=red
	verdict "$g" "repli : le retour à la version en vigueur remplace la version refusée" "POST rollback $repli_good → $c, $(last .status) : $(last .message)"
	restart_server
	o=$(overview)
	jq -e '.fallback == null and .saved == .applied' <<< "$o" > /dev/null 2>&1 && g=ok || g=red
	verdict "$g" "repli : au redémarrage suivant, retour à la normale" "enregistrée $(jq -r .saved <<< "$o"), en vigueur $(jq -r .applied <<< "$o"), fallback $(jq -c '.fallback // null' <<< "$o")"
}

# degrade, on a fresh installation: no version holds, the messages are closed, an import repairs, the next start is normal.
checks_degrade() {
	local o c g detail
	fresh inline
	prep inline
	degrade_setup
	o=$(overview)
	detail="enregistrée $(jq -r .saved <<< "$o"), en vigueur $(jq -r .applied <<< "$o"), masking_closed $(jq -r .masking_closed <<< "$o"), fallback $(jq -c '.fallback | {degraded, applied, rescue_only, refused: [.refused[]?.version]}' <<< "$o"), clusters chargés [$(cluster_ids)]"
	jq -e '.fallback.degraded == true and .fallback.applied == 0 and .masking_closed == true and (.fallback.refused | length) >= 1' <<< "$o" > /dev/null 2>&1 && g=ok || g=red
	verdict "$g" "dégradé : fallback.degraded et masking_closed" "$detail"
	c=$(call ops GET "clusters/atelier/topics/orders/messages?partition=0&offset=0&limit=1")
	{ [ "$c" = 503 ] && [ "$(last .code)" = masking_unavailable ]; } && g=ok || g=red
	verdict "$g" "dégradé : lecture des messages fermée (503 masking_unavailable)" "GET clusters/atelier/topics/orders/messages, en opérateur → $c $(last .code) : $(last .error)"
	c=$(save teams "$(stext teams)")
	{ [ "$c" = 409 ] && [ "$(last .code)" = repair_mode ]; } && g=ok || g=red
	verdict "$g" "dégradé : un enregistrement est refusé (409 repair_mode), seul l'import répare" "PUT teams → $c $(last .code)"
	# The repair: the text that names the new file of the key is imported, with the confirmation that it asks as a first version.
	import "$(cat "$work/reparation.yaml")" '{"dry_run": true}' > /dev/null
	shown=$(last '[.weaker[]? | "\(.kind) \(.detail)"] | join(", ")')
	c=$(import "$(cat "$work/reparation.yaml")" "$(confirmation "$pass")")
	{ [ "$c" = 200 ] && [ "$(last .status)" = saved ]; } && g=ok || g=red
	verdict "$g" "dégradé : l'import de réparation est accepté" "POST settings/import (les réglages d'avant la panne, nommant la clé de remplacement, $(wc -c < "$work/reparation.yaml") octets ; avertissements : ${shown:-aucun}) → $c, status $(last .status), repair_mode $(last .repair_mode) : $(last .message)"
	restart_server
	o=$(overview)
	jq -e '.fallback == null and .masking_closed == false and .saved == .applied' <<< "$o" > /dev/null 2>&1 && g=ok || g=red
	verdict "$g" "dégradé : au redémarrage suivant, plus de repli ni de masquage fermé" "enregistrée $(jq -r .saved <<< "$o"), en vigueur $(jq -r .applied <<< "$o"), fallback $(jq -c '.fallback // null' <<< "$o"), masking_closed $(jq -r .masking_closed <<< "$o")"
	c=$(call ops GET "clusters/atelier/topics/orders/messages?partition=0&offset=0&limit=1")
	{ [ "$c" = 200 ] && [[ "$(masked)" == *key* ]]; } && g=ok || g=red
	verdict "$g" "dégradé : les messages sont lus de nouveau, masqués" "GET messages → $c, champs masqués [$(masked)]"
}

if [ "$check" = 1 ]; then
	fresh normal
	prep normal
	checks_main
	checks_repli
	checks_degrade
	echo
	if ((n_red > 0)); then
		echo "ÉCHEC : $n_red ligne(s) rouge(s), $n_ok verte(s)"
		exit 1
	fi
	echo "ok : $n_ok lignes vertes, aucune rouge"
	exit 0
fi

# --- The demo ---------------------------------------------------------------------------------------------------------------
variant=normal
[ "$scenario" != degrade ] || variant=inline
fresh "$variant"
prep "$variant"
case "$scenario" in
	repli) repli_setup ;;
	degrade) degrade_setup ;;
esac

echo
echo "prêt : $link/settings (données simulées, rien de réel ; ni Kafka ni Docker)"
echo "  super   $pass   super administrateur : voit l'écran des réglages (même rôle d'opérateur que ops)"
echo "  ops     $pass   opérateur de tous les clusters : les réglages lui sont « introuvables »"
echo "  lecteur $pass   lecteur : introuvables aussi"
echo "  réglages préparés : $(overview | jq -r '"version \(.saved) enregistrée, \(.applied) en vigueur, en attente d'"'"'un redémarrage : \(.pending | join(", ") | if . == "" then "rien" else . end)"')"
case "$scenario" in
	"")
		echo "  À regarder (environ 10 minutes), en super sauf mention contraire :"
		echo "    1. $link/settings : l'écran des réglages ; reconnecté en ops ou en lecteur, la même adresse est « introuvable » (404, pas « interdit »)."
		echo "    2. $link/settings : ce qui est « à chaud » (équipes, masquage, seuils des alertes) et ce qui attend un redémarrage (clusters...) ; le bandeau « redémarrage demandé » vient du cluster Lyon renommé ; \`touch $work/redemarrer\` redémarre le serveur, le bandeau disparaît."
		echo "    3. $link/settings?section=teams : retirer legacy-events de l'équipe plateforme, Vérifier, Enregistrer ; puis $link/c/atelier/org?tab=teams : le changement y est, sans redémarrage."
		echo "    4. $link/settings?section=masking : ajouter {name: pii-client, topics: ['orders'], fields: [value.customer], method: last-4, category: PII}, Vérifier : la confirmation dit ce qui change ; Enregistrer ; puis $link/c/atelier/t/orders?tab=messages&partition=0&offset=0 en ops : customer est masqué."
		echo "    5. $link/settings?section=clusters : ajouter un cluster avec password_file: $work/secrets/nouveau.pw : la confirmation ET le mot de passe actuel sont demandés ; avec /etc/hostname : refusé, hors du dossier des secrets."
		echo "    6. $link/settings?view=versions : l'historique (qui, quand, quelles sections) ; choisir deux versions : la différence ; « Revenir à cette version » crée une version nouvelle."
		echo "    7. $link/settings?view=exchange : exporter, puis importer le texte exporté « à blanc » : rien ne change."
		echo "    8. $link/settings?section=teams : écrire topics: ['^(orders'] (parenthèse non fermée) : refusé avec sa ligne ; un YAML cassé (crochet non fermé) l'est aussi."
		echo "  Deux scénarios redémarrent le serveur, à lancer à part : KONCIERGE_DEMO_SCENARIO=repli (une version devient invalide) ou =degrade (aucune version valide)."
		echo "  Ne montre pas : l'annuaire (mode ldap, test de connexion, compte de secours) ni l'accès plateforme du MCP (hors de cette démo, sans annuaire)."
		;;
	repli)
		echo "  Scénario repli : la version $repli_bad a été enregistrée avec un fichier de secret (repli.pw), qui a été retiré, puis le serveur a redémarré."
		echo "    1. $link/settings : le bandeau dit « la version $repli_bad a été refusée au démarrage » avec sa raison et sa ligne ; la version $repli_good (la dernière confirmée) est en vigueur ; aucun « redémarrage demandé »."
		echo "    2. Le cluster Repli de la version refusée n'est pas chargé ; $link/settings?view=versions : l'historique garde les deux versions."
		echo "    3. Corriger : « Revenir à cette version » sur la version $repli_good (elle remplace la refusée), puis \`touch $work/redemarrer\` : plus de bandeau."
		;;
	degrade)
		echo "  Scénario degrade : le fichier hash.key, que toutes les versions nomment, est perdu, puis le serveur a redémarré : aucune version ne tient."
		echo "    1. $link/settings : « mode dégradé », les versions refusées ; seules les sections du fichier sont en vigueur et les messages sont fermés (503) : $link/c/atelier/t/orders?tab=messages&partition=0&offset=0 en ops le dit."
		echo "    2. Aucun enregistrement ni retour arrière (409) : seul l'import répare."
		echo "    3. $link/settings?view=exchange : coller le texte de $work/reparation.yaml (les réglages d'avant la panne, avec la clé de remplacement hash-remplacement.key), Essayer, confirmer et saisir demo-v27-pass, Appliquer ; puis \`touch $work/redemarrer\` : retour à la normale, messages ouverts."
		;;
esac
echo "  Ctrl-C arrête la démo."

while kill -0 "$server" 2> /dev/null; do
	if [ -e "$work/redemarrer" ]; then
		rm -f "$work/redemarrer"
		echo "redémarrage du serveur..."
		restart_server
		echo "redémarré : $link/settings"
	fi
	sleep 1
done
echo "koncierge s'est arrêté, voir $log" >&2
