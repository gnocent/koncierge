#!/usr/bin/env bash
# Criterion 8 of the v6, on real services, in WSL: Koncierge exports two
# simulated clusters to a real Elasticsearch (directly, _bulk) and to a real
# OpenTelemetry collector (OTLP/HTTP, which forwards to the same Elasticsearch
# and to a file), and what comes out is read back and compared with the API of
# Koncierge: the figures that do not move, a moving topic at the very date of a
# reading, an incident (a machine lost), the events. The outages of both
# targets are played as well (a node stopped, frozen, Koncierge restarted, the
# collector stopped).
#
#   recette/pass-export.sh [version[:secure] ...]      default: 8.19.23 9.5.5:secure
#
# Needs docker, jq 1.6+, curl, openssl and python3. The images are never
# pulled: docker.elastic.co/elasticsearch/elasticsearch:<version> and
# otel/opentelemetry-collector-contrib:latest must be there. One node of
# Elasticsearch per pass, single node, 512 MB of heap, security on:
#   - version alone: HTTP; the user elastic with a generated password, which
#     Koncierge reads from a file (username and password_file); the collector
#     receives on HTTP;
#   - version:secure: HTTPS with the CA of the node (ca_file); an API key
#     (api_key_file) of a role that holds only the privileges Koncierge needs;
#     the collector receives on HTTPS with a CA of the run (ca_file) and
#     demands a bearer token, which Koncierge reads from a file (header_files).
# Each pass takes about 10 minutes. Environment: KONCIERGE_BIN is the binary
# (bin/koncierge, make build), KONCIERGE_PASS_DIR the working directory
# (/tmp/koncierge-pass-export: the log of Koncierge, the files of the collector
# and the last documents compared stay there), SKIP_OUTAGES=1 leaves out the
# outages (about 5 minutes of the 10). Whatever happens, what the script starts
# is removed at the end: the server, the containers (their volumes too) and the
# network. Exit status 0 when every check passed.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
bin=${KONCIERGE_BIN:-$root/bin/koncierge}
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-export}
es_image=docker.elastic.co/elasticsearch/elasticsearch
otel_image=otel/opentelemetry-collector-contrib:latest
net=kc-recette-net
es_name=kc-recette-es
otel_name=kc-recette-otel
cluster=small

rows=()
fails=0
label=""
dir=""
server=""

# ---- cleanup ----

stop_server() {
	if [ -n "$server" ]; then
		kill "$server" 2> /dev/null || true
		wait "$server" 2> /dev/null || true
		server=""
	fi
}
stop_containers() {
	docker rm -fv "$es_name" "$otel_name" > /dev/null 2>&1 || true
	docker network rm "$net" > /dev/null 2>&1 || true
}
cleanup() {
	stop_server
	stop_containers
}

# ---- reporting ----

ok() { # name [detail]
	rows+=("$label|PASS|$1")
	printf 'PASS  [%s] %s%s\n' "$label" "$1" "${2:+ ($2)}"
}
ko() { # name detail
	rows+=("$label|FAIL|$1")
	fails=$((fails + 1))
	printf 'FAIL  [%s] %s -- %s\n' "$label" "$1" "${2:-}"
}
eq() { # name actual wanted
	if [ "$2" = "$3" ]; then ok "$1" "$2"; else ko "$1" "got '$2', wanted '$3'"; fi
}
check() { # name detail command...: passes when the command succeeds
	local name=$1 detail=$2
	shift 2
	if "$@" > /dev/null 2>&1; then ok "$name"; else ko "$name" "$detail"; fi
}
waitfor() { # seconds command...
	local n=$1 i
	shift
	for ((i = 0; i < n; i++)); do
		if "$@" > /dev/null 2>&1; then return 0; fi
		sleep 1
	done
	return 1
}

# ---- helpers ----

free_port() { python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])'; }

# es METHOD PATH [BODY]: a request to Elasticsearch as the superuser.
es() {
	local body=()
	if [ $# -ge 3 ]; then body=(-d "$3"); fi
	curl -sS --max-time 60 "${es_args[@]}" -X "$1" -H 'Content-Type: application/json' "$es_url$2" "${body[@]}"
}
es_up() { es GET '/_cluster/health?wait_for_status=yellow&timeout=1s' | jq -e '.status == "yellow" or .status == "green"'; }
es_refresh() { es POST '/_refresh' > /dev/null || true; }
# esget_jq PATH JQARGS...: GET a path and test the answer with jq -e.
esget_jq() {
	local path=$1
	shift
	es GET "$path" | jq -e "$@"
}
espost_jq() { # PATH BODY JQARGS...
	local path=$1 body=$2
	shift 2
	es POST "$path" "$body" | jq -e "$@"
}

# xc is the cluster that the checks look at: small, but for the incident.
xc=small

# esfind INDEX DATASET TIMESTAMP [FIELD=VALUE ...]: the documents of a dataset
# of the cluster xc at a date (every document of a period carries the date of
# its reading).
esfind() {
	local index=$1 ds=$2 ts=$3 f kv
	shift 3
	f=$(jq -nc --arg ds "$ds" --arg ts "$ts" --arg c "$xc" '[{term: {"event.dataset": $ds}}, {term: {"@timestamp": $ts}}, {term: {"kafka.cluster.name": $c}}]')
	for kv in "$@"; do
		f=$(jq -c --arg k "${kv%%=*}" --arg v "${kv#*=}" '. + [{term: {($k): $v}}]' <<< "$f")
	done
	es POST "/$index/_search" "$(jq -nc --argjson f "$f" '{size: 10000, track_total_hits: true, query: {bool: {filter: $f}}}')"
}

# frame_ts gives the date of the latest period that went through whole to
# Elasticsearch: the lag documents come last in a period.
frame_ts() {
	es POST '/koncierge-lag/_search' "$(jq -nc --arg c "$xc" '{size: 0, query: {bool: {filter: [{term: {"event.dataset": "koncierge.lag"}}, {term: {"kafka.cluster.name": $c}}]}}, aggs: {m: {max: {field: "@timestamp"}}}}')" |
		jq -r '.aggregations.m.value_as_string // empty'
}
# es_has_ts TIMESTAMP: a period dated so reached the lag stream.
es_has_ts() {
	es_refresh
	espost_jq /koncierge-lag/_search "$(jq -nc --arg ts "$1" '{size: 0, query: {term: {"@timestamp": $ts}}}')" '.hits.total.value > 0'
}

# es_otel_has_ts TIMESTAMP N: the collector has written the 12 partitions of
# clickstream (N documents) of the cluster small, dated so; it writes in several
# bulks, so the first documents are not all of them.
es_otel_has_ts() {
	es_refresh
	espost_jq /metrics-koncierge.otel-recette/_search "$(jq -nc --arg ts "$1" '{size: 0, track_total_hits: true, query: {bool: {filter: [{term: {"@timestamp": $ts}}, {term: {"resource.attributes.koncierge.cluster": "small"}}, {term: {"attributes.topic": "clickstream"}}, {exists: {field: "metrics.kafka.partition.current_offset"}}]}}}')" --argjson n "$2" '.hits.total.value >= $n'
}

api() { curl -sS --max-time 30 "$base/api/v1/$1"; }
mval() { # metric target: a counter or gauge of /metrics, 0 when absent
	curl -s --max-time 10 "$base/metrics" | awk -v p="$1{target=\"$2\"} " 'index($0, p) == 1 { print $NF; f = 1 } END { if (!f) print 0 }'
}
mint() { printf '%.0f' "$(mval "$1" "$2")"; }
metric_gt() { [ "$(mint "$1" "$2")" -gt "$3" ]; }
metric_eq() { [ "$(mint "$1" "$2")" = "$3" ]; }

# act BODY: plans an action of the simulated cluster, then runs what the plan
# showed, like the interface does.
act() {
	local csrf plan run out
	csrf=$(curl -s -c "$dir/cookies" -b "$dir/cookies" "$base/api/v1/session" | jq -r '.csrf // ""')
	post() { # path body
		curl -s -c "$dir/cookies" -b "$dir/cookies" -X POST -H 'Content-Type: application/json' \
			-H 'X-Requested-With: koncierge' -H "X-CSRF-Token: $csrf" -d "$2" "$base/api/v1/clusters/$cluster/actions/$1"
	}
	plan=$(post plan "$1")
	# A message.produce runs once, on the token its preview gave (train 2 26-R1); the others have none.
	run=$(jq -c --argjson p "$plan" '. + {fingerprint: $p.fingerprint, confirm: ($p.confirm // ""), execution_token: ($p.execution_token // "")}' <<< "$1")
	out=$(post execute "$run")
	echo "$out" >> "$dir/act.log"
	jq -e 'has("error") | not' <<< "$out" > /dev/null
}
config_n=60000
two_actions() { # a configuration change and a message: an action event and an audit entry each
	config_n=$((config_n + 1))
	act "{\"kind\":\"topic.config\",\"topic\":\"payments\",\"config\":{\"min.compaction.lag.ms\":\"$config_n\"}}" || ko "action topic.config" "refused"
	act '{"kind":"message.produce","topic":"orders","key":"order-1042","value":"{\"status\":\"returned\"}"}' || ko "action message.produce" "refused"
}

# The ids of the events of the audit trail, which Koncierge sends as a:<id>.
audit_ids() { api 'audit?limit=500' | jq -r --argjson floor "$audit_floor" '.[] | select(.id > $floor) | "a:\(.id)"'; }

# es_has_all FILE: every id of the file is in the events stream exactly once.
es_has_all() {
	es_refresh
	local want got
	want=$(sort -u "$1" | wc -l)
	got=$(es POST /koncierge-events/_search "$(jq -nc --rawfile ids "$1" '{size: 0, query: {terms: {"event.id": ($ids | split("\n") | map(select(. != "")))}},
		aggs: {i: {terms: {field: "event.id", size: 10000}}}}')" |
		jq -r '.aggregations.i.buckets | map(select(.doc_count == 1)) | length')
	[ "$got" = "$want" ]
}
# es_duplicates counts the events that are in the stream more than once.
es_duplicates() {
	es POST /koncierge-events/_search '{"size":0,"aggs":{"i":{"terms":{"field":"event.id","size":10000,"min_doc_count":2}}}}' |
		jq -r '.aggregations.i.buckets | length'
}
# otlp_has_all FILE: every id of the file reached the collector as a log record.
otlp_has_all() {
	jq -r '.resourceLogs[].scopeLogs[].logRecords[].attributes[] | select(.key == "event.id") | .value.stringValue' "$dir"/out/logs*.jsonl 2> /dev/null | sort -u > "$dir/otlp-ids.txt" || true
	[ -z "$(comm -23 <(sort -u "$1") "$dir/otlp-ids.txt")" ]
}
otlp_twice() { # event ids that reached the collector more than once
	jq -r '.resourceLogs[].scopeLogs[].logRecords[].attributes[] | select(.key == "event.id") | .value.stringValue' "$dir"/out/logs*.jsonl 2> /dev/null | sort | uniq -d | wc -l
}
# otlp_request NS: the request of the collector whose data points are dated NS.
otlp_request() { grep -F "\"timeUnixNano\":\"$1\"" "$dir/out/metrics.jsonl" | tail -n 1; }
otel_logged() {
	docker logs "$otel_name" > "$dir/otel.log" 2>&1
	grep -q 'otelcol.signal.: .metrics' "$dir/otel.log"
}

# jq definitions for the OTLP JSON that the collector writes.
otlp_jq='def attrs: (.attributes // []) | map({key: .key, value: (.value.stringValue // .value.intValue // .value.doubleValue)}) | from_entries;
def points(n): [.resourceMetrics[] | select(.resource.attributes | map(select(.key == "koncierge.cluster" and .value.stringValue == $xc)) | length == 1)
	| .scopeMetrics[].metrics[] | select(.name == n) | (.gauge // .sum).dataPoints[] | . + {a: attrs}];
def num: (.asInt // .asDouble) | tonumber;
'
# otlpjq is jq -e on the requests of the collector, for the cluster xc.
otlpjq() { jq -e --arg xc "$xc" "$@"; }

# ---- one pass: a version of Elasticsearch ----

start_es() { # version secure(0|1)
	local args=(-e discovery.type=single-node -e "ES_JAVA_OPTS=-Xms512m -Xmx512m" -e "ELASTIC_PASSWORD=$es_pw" -e xpack.ml.enabled=false)
	# With the security settings left alone, the node starts on HTTPS with a CA of its own.
	if [ "$2" = 0 ]; then args+=(-e xpack.security.enabled=true -e xpack.security.http.ssl.enabled=false); fi
	docker run -d --pull=never --name "$es_name" --network "$net" -p "127.0.0.1:$es_port:9200" "${args[@]}" "$es_image:$1" > /dev/null
}

start_otel() { # secure(0|1)
	mkdir -p "$dir/out" "$dir/certs"
	chmod 777 "$dir/out"
	local scheme=http drop=(-e '/\[tls\]$/d')
	if [ "$1" = 1 ]; then
		scheme=https
		drop=()
		# A CA of the run, the certificate of the receiver for localhost, and a token.
		openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=koncierge-recette-ca" -keyout "$dir/certs/ca.key" -out "$dir/certs/ca.crt" 2> /dev/null
		openssl req -newkey rsa:2048 -nodes -subj "/CN=localhost" -keyout "$dir/certs/otlp.key" -out "$dir/certs/otlp.csr" 2> /dev/null
		printf 'subjectAltName=DNS:localhost,IP:127.0.0.1\n' > "$dir/certs/san.cnf"
		openssl x509 -req -in "$dir/certs/otlp.csr" -CA "$dir/certs/ca.crt" -CAkey "$dir/certs/ca.key" -CAcreateserial -days 1 -extfile "$dir/certs/san.cnf" -out "$dir/certs/otlp.crt" 2> /dev/null
		chmod 644 "$dir/certs/"*
		otlp_token="tk-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"
		printf 'Bearer %s' "$otlp_token" > "$dir/otlp-authorization.txt"
	fi
	sed "${drop[@]}" -e 's/ *# \[[a-z]*\]$//' "$root/recette/otelcol.yaml" > "$dir/otelcol.yaml"
	docker run -d --pull=never --name "$otel_name" --network "$net" -p "127.0.0.1:$otlp_port:4318" \
		-v "$dir/out:/out" -v "$dir/certs:/certs:ro" -v "$dir/otelcol.yaml:/etc/otelcol.yaml:ro" \
		-e "ES_URL=$scheme://$es_name:9200" -e ES_USER=elastic -e "ES_PASSWORD=$es_pw" -e "OTLP_TOKEN=$otlp_token" \
		"$otel_image" --config /etc/otelcol.yaml > /dev/null
}
# otel_up: the receiver takes an empty request (with the token and the CA, in the secure variant).
otel_up() {
	local args=()
	if [ "$secure" = 1 ]; then args=(--cacert "$dir/certs/ca.crt" -H "Authorization: Bearer $otlp_token"); fi
	[ "$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/x-protobuf' "${args[@]}" "$otlp_url/v1/metrics")" = 200 ]
}

start_server() {
	"$bin" serve -config "$dir/koncierge.yaml" >> "$dir/koncierge.log" 2>&1 &
	server=$!
	if ! waitfor 60 curl -sf "$base/healthz"; then
		echo "Koncierge did not start:"
		tail -n 20 "$dir/koncierge.log"
		exit 1
	fi
	# What the first start writes before its export is placed (the migration of the settings, a:1) is history
	# that a new target does not get (eventBackfill): the entries counted are those that follow.
	[ -n "$audit_floor" ] || audit_floor=$(api 'audit?limit=500' | jq '[.[].id] | max // 0')
}

periods_ge() { metric_gt koncierge_export_periods_sent_total elastic $(($1 - 1)) && metric_gt koncierge_export_periods_sent_total otlp $(($1 - 1)); }

run_pass() { # version[:secure]
	local version=${1%%:*} secure=0
	if [ "${1#*:}" = secure ]; then secure=1; fi
	label=$1
	dir="$work/${1//:/-}"
	rm -rf "$dir"
	audit_floor=
	mkdir -p "$dir"
	stop_containers
	server=""
	es_port=$(free_port)
	otlp_port=$(free_port)
	otlp_token=""
	otlp_url=http://127.0.0.1:$otlp_port
	if [ "$secure" = 1 ]; then otlp_url=https://localhost:$otlp_port; fi
	port=$(free_port)
	base=http://127.0.0.1:$port
	es_pw="kc-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"
	printf '%s' "$es_pw" > "$dir/es.pw"
	echo
	echo "=== Elasticsearch $version, $([ $secure = 1 ] && echo 'HTTPS with a CA, API key' || echo 'HTTP, user and password'); collector; Koncierge on :$port ==="

	docker network create "$net" > /dev/null
	start_es "$version" "$secure"
	if [ $secure = 1 ]; then
		es_url=https://localhost:$es_port
		es_args=(-u "elastic:$es_pw" --cacert "$dir/http_ca.crt")
		# The CA appears when the node has started.
		waitfor 120 docker cp "$es_name:/usr/share/elasticsearch/config/certs/http_ca.crt" "$dir/http_ca.crt" || {
			ko "es: the CA of the node" "not found"
			return
		}
	else
		es_url=http://127.0.0.1:$es_port
		es_args=(-u "elastic:$es_pw")
	fi
	if ! waitfor 180 es_up; then
		ko "es: the node starts" "no answer in 3 minutes"
		docker logs --tail 20 "$es_name" 2>&1 || true
		return
	fi
	ok "es: the node is up" "$(es GET / | jq -r .version.number)"
	start_otel "$secure"
	waitfor 60 otel_up || {
		ko "collector: receives" "no answer on /v1/metrics"
		docker logs --tail 20 "$otel_name" 2>&1 || true
		return
	}
	ok "collector: receives OTLP/HTTP" "contrib $(docker logs "$otel_name" 2>&1 | grep -o 'Version.: .[0-9.]*' | head -n 1)"
	if [ $secure = 1 ]; then
		eq "collector: refuses a request without the token (HTTP status)" "$(curl -s -o /dev/null -w '%{http_code}' --cacert "$dir/certs/ca.crt" -X POST -H 'Content-Type: application/x-protobuf' "$otlp_url/v1/metrics")" 401
		check "collector: refuses a client that does not know its CA (TLS)" "answered" bash -c "! curl -s -o /dev/null -X POST '$otlp_url/v1/metrics'"
	fi

	local drop=(-e '/\[apikey\]$/d')
	if [ $secure = 1 ]; then
		# The least a key needs, found by trying (9.5.5): to put the policies and the
		# templates (manage_ilm, manage_index_templates), to create the data streams
		# and write (create_index, create_doc, view_index_metadata for the checks of
		# the setup), auto_configure for the events (their fields under koncierge.*
		# are mapped as they come: indices:admin/mapping/auto_put) and, for
		# koncierge check only, to read the version (monitor). The privilege manage
		# on the indices adds the rollover to a newer mapping when the template
		# changes; without it that step is told and skipped.
		local key
		key=$(es POST /_security/api_key '{"name":"koncierge-recette","role_descriptors":{"koncierge":{
			"cluster":["monitor","manage_ilm","manage_index_templates"],
			"indices":[{"names":["koncierge-*"],"privileges":["auto_configure","create_index","create_doc","view_index_metadata"]}]}}}' | jq -r '.encoded // empty')
		if [ -z "$key" ]; then
			ko "es: an API key for Koncierge" "none made"
			return
		fi
		printf '%s' "$key" > "$dir/es.key"
		drop=(-e '/\[password\]$/d')
	else
		drop+=(-e '/\[tls\]$/d')
	fi
	sed "${drop[@]}" -e 's/ *# \[[a-z]*\]$//' \
		-e "s|LISTEN_PORT|$port|" -e "s|DATA_DIR|$dir/data|" -e "s|OTLP_URL|$otlp_url|" -e "s|ES_URL|$es_url|" \
		-e "s|AUTH_FILE|$dir/otlp-authorization.txt|" -e "s|OTLP_CA|$dir/certs/ca.crt|" \
		-e "s|PW_FILE|$dir/es.pw|" -e "s|KEY_FILE|$dir/es.key|" -e "s|CA_FILE|$dir/http_ca.crt|" recette/export.yaml > "$dir/koncierge.yaml"
	start_server
	echo "waiting for three periods (45 s)..."
	waitfor 150 periods_ge 3 || ko "export: three periods went through to each target" "not within 150 s"
	sleep 3
	es_refresh

	check_setup
	check_documents
	check_values
	check_moving
	check_otlp
	check_counters
	check_incident
	check_events
	if [ "${SKIP_OUTAGES:-0}" != 1 ]; then
		outage_elastic_stopped
		outage_koncierge_restart
		outage_collector_stopped
		outage_elastic_blackhole
	fi
	check_secrets
	# Last, with Koncierge stopped: a backing index that is read-only would refuse
	# the documents whose date it still covers.
	stop_server
	check_downsample
	stop_containers
}

# ---- the checks ----

check_setup() {
	echo "--- setup: data streams, time series, lifecycle"
	local ds t
	ds=$(es GET '/_data_stream/koncierge-*')
	eq "es: data streams koncierge-metrics, koncierge-lag, koncierge-events exist" \
		"$(jq -r '[.data_streams[].name] | sort | join(",")' <<< "$ds")" "koncierge-events,koncierge-lag,koncierge-metrics"
	for t in metrics lag; do
		eq "es: koncierge-$t is a time series data stream (index.mode)" "$(jq -r --arg n "koncierge-$t" '.data_streams[] | select(.name == $n) | .index_mode' <<< "$ds")" time_series
	done
	eq "es: koncierge-events is a standard data stream" "$(jq -r '.data_streams[] | select(.name == "koncierge-events") | .index_mode' <<< "$ds")" standard
	check "es: koncierge-metrics routes on its keyword dimensions (index.routing_path)" "no routing_path" \
		esget_jq '/koncierge-metrics/_settings?flat_settings=true' '[.[].settings["index.routing_path"]] | all(. != null and (index("event.dataset") != null) and (index("kafka.cluster.name") != null))'
	check "es: lifecycle policies koncierge-timeseries (hot, warm downsample 1h, delete) and koncierge-events exist" "missing" \
		esget_jq '/_ilm/policy/koncierge-timeseries,koncierge-events' '(.["koncierge-timeseries"].policy.phases | .warm.actions.downsample.fixed_interval == "1h" and .hot.actions.rollover != null and .delete != null) and (.["koncierge-events"].policy.phases.hot.actions.rollover != null)'
	for t in metrics lag events; do
		check "es: koncierge-$t is managed by its lifecycle policy" "not managed" esget_jq "/koncierge-$t/_ilm/explain" '[.indices[] | select(.managed == true and (.policy | startswith("koncierge-")))] | length >= 1'
	done
	check "es: index templates koncierge-metrics, -lag, -events are installed (version 3)" "missing" \
		esget_jq '/_index_template/koncierge-*' '[.index_templates[] | select(.index_template.version == 3)] | length == 3'
}

check_documents() {
	echo "--- documents: every event.dataset, one per replica"
	local ts counts d sum
	ts=$(frame_ts)
	if [ -z "$ts" ]; then
		ko "es: a period is in koncierge-lag" "none"
		return
	fi
	counts=$(es POST /koncierge-metrics/_search "$(jq -nc --arg ts "$ts" --arg c "$xc" '{size: 0, query: {bool: {filter: [{term: {"@timestamp": $ts}}, {term: {"kafka.cluster.name": $c}}]}}, aggs: {d: {terms: {field: "event.dataset", size: 50}}}}')" |
		jq -c '[.aggregations.d.buckets[] | {(.key): .doc_count}] | add')
	echo "$counts" > "$dir/es-counts.json"
	for d in kafka.partition kafka.consumergroup koncierge.cluster koncierge.broker koncierge.topic koncierge.group koncierge.problem; do
		check "es: documents of event.dataset $d in koncierge-metrics" "$counts" jq -e --arg d "$d" '.[$d] > 0' <<< "$counts"
	done
	check "es: documents of event.dataset koncierge.lag in koncierge-lag" "none" \
		espost_jq /koncierge-lag/_search '{"size":0,"query":{"term":{"event.dataset":"koncierge.lag"}}}' '.hits.total.value > 0'
	# The oracle: the API, whose figures of this cluster that are counted do not move.
	sum=$(api "clusters/$cluster/summary")
	eq "es: kafka.partition has one document per replica (replicas in the API)" "$(jq -r '.["kafka.partition"]' <<< "$counts")" "$(jq -r '.counts.replicas' <<< "$sum")"
	eq "es: kafka.consumergroup has one document per group and partition (API)" "$(jq -r '.["kafka.consumergroup"]' <<< "$counts")" "$(api "clusters/$cluster/groups" | jq -r '[.items[].partitions] | add')"
	eq "es: koncierge.broker has one document per broker (API)" "$(jq -r '.["koncierge.broker"]' <<< "$counts")" "$(jq -r '.counts.brokers' <<< "$sum")"
	eq "es: koncierge.topic has one document per topic (API)" "$(jq -r '.["koncierge.topic"]' <<< "$counts")" "$(jq -r '.counts.topics' <<< "$sum")"
	eq "es: koncierge.group has one document per group (API)" "$(jq -r '.["koncierge.group"]' <<< "$counts")" "$(jq -r '.counts.groups' <<< "$sum")"
}

# check_values compares what Elasticsearch holds of the latest period with the
# API, on the objects whose figures do not move in the simulator (orders,
# billing, analytics): the topic orders, its partition 0, and the groups billing
# (caught up) and analytics (stopped, 333 messages behind on each partition).
check_values() {
	echo "--- values: Elasticsearch equals the API (the figures that do not move)"
	local ts topic part grp pos docs g n issues
	ts=$(frame_ts)
	topic=$(api "clusters/$cluster/topics/orders")
	echo "$topic" > "$dir/api-topic-orders.json"
	api "clusters/$cluster/topics" > "$dir/api-topics.json"

	docs=$(esfind koncierge-metrics koncierge.topic "$ts" kafka.topic.name=orders)
	echo "$docs" > "$dir/es-topic-orders.json"
	check "values: topic orders, partitions, size in bytes, production rate and under-replicated partitions equal the API" "$(jq -c '.hits.hits[0]._source.kafka.topic' <<< "$docs")" \
		jq -e --slurpfile t "$dir/api-topics.json" --argjson s "$(jq -c .summary <<< "$topic")" '
			.hits.hits[0]._source.kafka.topic as $d | ($t[0].items[] | select(.name == "orders")) as $a
			| $d.partitions == $s.partitions and $d.size_bytes == $a.bytes and $d.under_replicated == $s.under_replicated and $d.produce_rate == $s.rate' <<< "$docs"

	part=$(jq -c '.partitions[] | select(.id == 0)' <<< "$topic")
	docs=$(esfind koncierge-metrics kafka.partition "$ts" kafka.topic.name=orders kafka.partition.id=0)
	echo "$docs" > "$dir/es-partition-orders-0.json"
	check "values: partition orders-0, one document per replica with the replicas, ISR, leader, offsets and sizes of the API" "$(jq -c '[.hits.hits[]._source.kafka.partition]' <<< "$docs")" \
		jq -e --argjson a "$part" '
			[.hits.hits[]._source.kafka] as $k
			| ($k | map(.partition.partition.replica) | sort) == ($a.replicas | sort)
			and ($k | map(select(.partition.partition.insync_replica) | .partition.partition.replica) | sort) == ($a.isr | sort)
			and ($k | map(select(.partition.partition.is_leader) | .partition.partition.replica)) == [$a.leader]
			and all($k[]; .partition.partition.leader == $a.leader and .partition.offset.newest == $a.end and .partition.offset.oldest == $a.start)
			and ($k | map(.partition.size_bytes) | add) == $a.size' <<< "$docs"

	for grp in billing analytics; do
		g=$(api "clusters/$cluster/groups/$grp")
		docs=$(esfind koncierge-metrics koncierge.group "$ts" "kafka.consumergroup.id=$grp")
		echo "$docs" > "$dir/es-group-$grp.json"
		check "values: group $grp, state, members and total lag equal the API" "$(jq -c '.hits.hits[0]._source.kafka.consumergroup' <<< "$docs")" \
			jq -e --argjson s "$(jq -c .summary <<< "$g")" '.hits.hits[0]._source.kafka.consumergroup as $d | $d.state == $s.state and $d.members == $s.members and $d.lag_sum == $s.lag' <<< "$docs"

		pos=$(api "clusters/$cluster/groups/$grp/topics/orders")
		echo "$pos" > "$dir/api-group-$grp-orders.json"
		docs=$(esfind koncierge-metrics kafka.consumergroup "$ts" "kafka.consumergroup.id=$grp" kafka.topic.name=orders)
		echo "$docs" > "$dir/es-positions-$grp.json"
		check "values: group $grp on orders, one document per partition with the committed offset and the lag of the API" "$(jq -c '[.hits.hits[]._source.kafka.consumergroup | {partition, offset, consumer_lag}]' <<< "$docs")" \
			jq -e --argjson a "$(jq -c .positions <<< "$pos")" '
				([.hits.hits[]._source.kafka.consumergroup | {p: .partition, c: .offset, l: .consumer_lag}] | sort_by(.p))
				== ([$a[] | {p: .partition, c: .commit, l: .lag}] | sort_by(.p)) and ($a | length) == 6' <<< "$docs"

		docs=$(esfind koncierge-lag koncierge.lag "$ts" "kafka.consumergroup.id=$grp" kafka.topic.name=orders)
		echo "$docs" > "$dir/es-lag-$grp.json"
		check "values: lag document of $grp on orders, lag in messages and bracket of the delay equal the API" "$(jq -c '.hits.hits[0]._source.kafka.lag' <<< "$docs")" \
			jq -e --argjson r "$(jq -c .reading <<< "$pos")" '
				.hits.hits[0]._source.kafka.lag as $l
				| $l.offsets_sum == $r.lag and (($l.consume_rate - $r.rate) | fabs) < 0.000001
				and (if $r.behind.open then ($l.method == "bracket_open" and ($l | has("seconds_upper") | not) and $l.seconds_lower > 0)
					else ($l.method == "bracket" and $l.seconds_lower == ($r.behind.lo / 1000) and $l.seconds_upper == ($r.behind.hi / 1000)) end)' <<< "$docs"
	done

	for n in 1 2 3; do
		ts=$(frame_ts)
		issues=$(api "clusters/$cluster/issues")
		docs=$(esfind koncierge-metrics koncierge.problem "$ts")
		echo "$docs" > "$dir/es-problems.json"
		if jq -e --argjson i "$issues" '([.hits.hits[]._source.kafka.problem | {id, kind, severity, total}] | sort_by(.id)) == ([$i.items[] | {id, kind, severity, total}] | sort_by(.id))' <<< "$docs" > /dev/null; then
			ok "values: the open problems (id, kind, severity, objects) equal /issues"
			return
		fi
		sleep 6
	done
	ko "values: the open problems equal /issues" "$(jq -c '[.hits.hits[]._source.kafka.problem.id]' <<< "$docs") against $(jq -c '[.items[].id]' <<< "$issues")"
}

# check_moving reads the API, then waits for the documents of that very reading
# in Elasticsearch and in the collector: they are dated by it, so the figures of
# clickstream (60 messages a second) have to be equal, not nearly.
check_moving() {
	echo "--- values: a moving topic (clickstream), compared at the very date of one reading"
	local try snap grp at ts="" ns docs req f="$dir/out/metrics.jsonl"
	for try in 1 2 3 4 5; do
		# The offsets are read every 15 s, the topology every 30 s, and the API dates
		# a topic by the topology: the date of a reading of the offsets is the one
		# that the summary gives, and a reading is whole when it did not change
		# between the first and the last of the three requests.
		at=$(api "clusters/$cluster/summary" | jq -r .collection.last_offsets_at)
		snap=$(api "clusters/$cluster/topics/clickstream")
		grp=$(api "clusters/$cluster/groups/clickstream-agg/topics/clickstream")
		[ "$at" = "$(api "clusters/$cluster/summary" | jq -r .collection.last_offsets_at)" ] || continue
		ts=$(date -u -d "@$((at / 1000))" +%Y-%m-%dT%H:%M:%S).$(printf %03d $((at % 1000)))Z
		ns="${at}000000"
		# The document of that reading leaves with the next period, if the reading was the latest then.
		if waitfor 35 es_has_ts "$ts"; then break; fi
		ts=""
	done
	if [ -z "$ts" ]; then
		ko "moving: the reading of clickstream is in Elasticsearch" "no period carried one of the readings tried"
		return
	fi
	echo "$snap" > "$dir/api-clickstream.json"
	echo "$grp" > "$dir/api-clickstream-group.json"

	docs=$(esfind koncierge-metrics kafka.partition "$ts" kafka.topic.name=clickstream)
	echo "$docs" > "$dir/es-clickstream-partitions.json"
	check "moving: clickstream, end and start offsets of the 12 partitions, on every replica, equal the API at $ts" "$(jq -c '.hits.total.value' <<< "$docs") docs, see $dir/es-clickstream-partitions.json" \
		jq -e --argjson a "$(jq -c .partitions <<< "$snap")" '
			[.hits.hits[]._source.kafka | {p: .partition.id, e: .partition.offset.newest, s: .partition.offset.oldest}]
			| group_by(.p) | map({p: .[0].p, e: .[0].e, s: .[0].s, same: (unique | length == 1)}) as $d
			| ($a | length) == 12 and ($d | length) == 12 and all($d[]; .same)
			and ($d | sort_by(.p) | map({p, e, s})) == ($a | sort_by(.id) | map({p: .id, e: .end, s: .start}))' <<< "$docs"
	# The sizes come from the log directories, read on their own pace (every 30 s):
	# the API, asked a few seconds later, may hold a newer reading of them.
	check "moving: clickstream, the size of the 12 partitions (all replicas) is that of the API within 1 %" "see $dir/es-clickstream-partitions.json" \
		jq -e --argjson a "$(jq -c .partitions <<< "$snap")" '
			[.hits.hits[]._source.kafka | {p: .partition.id, z: .partition.size_bytes}] | group_by(.p) | map({p: .[0].p, z: (map(.z) | add)}) | sort_by(.p) as $d
			| ($a | sort_by(.id)) as $s
			| ($d | length) == 12 and all(range(0; 12) as $i | (($d[$i].z - $s[$i].size) | fabs) <= ($s[$i].size * 0.01); .)' <<< "$docs"
	check "moving: clickstream, the production rate of each leader partition equals the API" "see $dir/es-clickstream-partitions.json" \
		jq -e --argjson a "$(jq -c .partitions <<< "$snap")" '
			([.hits.hits[]._source.kafka | select(.partition.partition.is_leader) | {p: .partition.id, r: .partition.produce_rate}] | sort_by(.p)) as $d
			| ($a | sort_by(.id)) as $s
			| ($d | length) == 12 and all(range(0; 12) as $i | ((($d[$i].r // -1) - $s[$i].rate) | fabs) < 0.000001; .)' <<< "$docs"

	docs=$(esfind koncierge-metrics kafka.consumergroup "$ts" kafka.consumergroup.id=clickstream-agg kafka.topic.name=clickstream)
	echo "$docs" > "$dir/es-clickstream-positions.json"
	check "moving: group clickstream-agg, committed offset and lag of the 12 partitions equal the API at $ts" "$(jq -c '.hits.total.value' <<< "$docs") docs" \
		jq -e --argjson a "$(jq -c .positions <<< "$grp")" '
			([.hits.hits[]._source.kafka.consumergroup | {p: .partition, c: .offset, l: .consumer_lag}] | sort_by(.p)) == ([$a[] | {p: .partition, c: .commit, l: .lag}] | sort_by(.p)) and ($a | length) == 12' <<< "$docs"
	docs=$(esfind koncierge-lag koncierge.lag "$ts" kafka.consumergroup.id=clickstream-agg kafka.topic.name=clickstream)
	echo "$docs" > "$dir/es-clickstream-lag.json"
	check "moving: lag document of clickstream-agg on clickstream, lag and read rate equal the API" "$(jq -c '.hits.hits[0]._source.kafka.lag' <<< "$docs"), see $dir/api-clickstream-group.json" \
		jq -e --argjson r "$(jq -c .reading <<< "$grp")" '.hits.hits[0]._source.kafka.lag as $l | $l.offsets_sum == $r.lag and (($l.consume_rate - $r.rate) | fabs) < 0.000001' <<< "$docs"

	# Through the collector, the same reading: the data points are dated by it.
	if ! waitfor 20 otlp_request "$ns"; then
		ko "moving (collector): the collector received the reading of clickstream" "no data point dated $ns in $f"
		return
	fi
	req=$(otlp_request "$ns")
	check "moving (collector): kafka.partition.current_offset and oldest_offset of the 12 partitions of clickstream equal the API" "see $f" \
		otlpjq --argjson a "$(jq -c .partitions <<< "$snap")" "$otlp_jq"'
			(points("kafka.partition.current_offset") | map(select(.a.topic == "clickstream") | {p: (.a.partition | tonumber), e: num}) | sort_by(.p)) as $e
			| (points("kafka.partition.oldest_offset") | map(select(.a.topic == "clickstream") | {p: (.a.partition | tonumber), s: num}) | sort_by(.p)) as $s
			| ($e | map(.e)) == ($a | sort_by(.id) | map(.end)) and ($s | map(.s)) == ($a | sort_by(.id) | map(.start)) and ($e | length) == 12' <<< "$req"
	check "moving (collector): kafka.consumer_group.lag of clickstream-agg on the 12 partitions equals the API" "see $f" \
		otlpjq --argjson a "$(jq -c .positions <<< "$grp")" "$otlp_jq"'
			(points("kafka.consumer_group.lag") | map(select(.a.group == "clickstream-agg" and .a.topic == "clickstream") | {p: (.a.partition | tonumber), l: num}) | sort_by(.p))
			== ($a | sort_by(.partition) | map({p: .partition, l: .lag}))' <<< "$req"
	# And what the collector wrote into Elasticsearch from it, a second or two later.
	waitfor 40 es_otel_has_ts "$ts" 12 || true
	docs=$(es POST '/metrics-koncierge.otel-recette/_search' "$(jq -nc --arg ts "$ts" '{size: 100, query: {bool: {filter: [{term: {"resource.attributes.koncierge.cluster": "small"}}, {term: {"attributes.topic": "clickstream"}}, {exists: {field: "metrics.kafka.partition.current_offset"}}, {term: {"@timestamp": $ts}}]}}}')")
	echo "$docs" > "$dir/es-otel-clickstream.json"
	check "moving (collector to Elasticsearch): metrics.kafka.partition.current_offset of the 12 partitions equals the API" "$(jq -c '.hits.total' <<< "$docs")" \
		jq -e --argjson a "$(jq -c .partitions <<< "$snap")" '([.hits.hits[]._source | {p: (.attributes.partition | tonumber), e: .metrics["kafka.partition.current_offset"]}] | sort_by(.p)) == ($a | sort_by(.id) | map({p: .id, e: .end}))' <<< "$docs"
}

check_otlp() {
	echo "--- OTLP: the collector received the names of kafkametrics, and they landed in Elasticsearch"
	local f="$dir/out/metrics.jsonl" last names n fields docs
	local kafkametrics=(kafka.brokers kafka.topic.partitions kafka.partition.current_offset kafka.partition.oldest_offset kafka.partition.replicas
		kafka.partition.replicas_in_sync kafka.consumer_group.lag kafka.consumer_group.lag_sum kafka.consumer_group.offset kafka.consumer_group.members)
	last=$(tail -n 1 "$f")
	echo "$last" > "$dir/otlp-last-request.json"
	names=$(jq -r '[.resourceMetrics[].scopeMetrics[].metrics[].name] | unique | .[]' <<< "$last")
	for n in "${kafkametrics[@]}"; do
		check "collector: metric $n (kafkametrics) received" "absent" grep -qxF "$n" <<< "$names"
	done
	for n in kafka.broker.online kafka.broker.disk.used kafka.topic.size kafka.topic.produce_rate kafka.partition.size kafka.partition.leader \
		kafka.consumer_group.lag_total kafka.consumer_group.lag_seconds.lower kafka.consumer_group.topic.lag_seconds.lower kafka.problems; do
		check "collector: metric $n (beyond kafkametrics) received" "absent" grep -qxF "$n" <<< "$names"
	done
	echo "      info: $(grep -c . <<< "$names") distinct metrics in the last request"
	check "collector: resource kafka.cluster.alias is the name of the cluster" "$(jq -c '.resourceMetrics[0].resource.attributes[0:5]' <<< "$last")" \
		jq -e '[.resourceMetrics[].resource.attributes | select(map(select(.key == "koncierge.cluster" and .value.stringValue == "small")) | length == 1) | map(select(.key == "kafka.cluster.alias" and .value.stringValue == "Small")) | length] == [1]' <<< "$last"
	check "collector: kafka.topic.partitions of orders is 6 and kafka.brokers is the number of brokers of the API" "see $dir/otlp-last-request.json" \
		otlpjq --arg b "$(api "clusters/$cluster/summary" | jq -r .counts.brokers)" "$otlp_jq"'
			(points("kafka.topic.partitions") | map(select(.a.topic == "orders") | num)) == [6] and (points("kafka.brokers") | map(num)) == [($b | tonumber)]' <<< "$last"
	check "collector: orders-0 current_offset, billing and analytics lag, lag_sum and members equal the API" "see $dir/otlp-last-request.json" \
		otlpjq --argjson a "$(jq -c .positions "$dir/api-group-analytics-orders.json")" --argjson b "$(jq -c .positions "$dir/api-group-billing-orders.json")" \
			--argjson o "$(jq -c '.partitions[] | select(.id == 0)' "$dir/api-topic-orders.json")" "$otlp_jq"'
			(points("kafka.partition.current_offset") | map(select(.a.topic == "orders" and .a.partition == "0") | num)) == [$o.end]
			and (points("kafka.consumer_group.lag") | map(select(.a.group == "analytics" and .a.topic == "orders") | {p: (.a.partition | tonumber), l: num}) | sort_by(.p)) == ($a | sort_by(.partition) | map({p: .partition, l: .lag}))
			and (points("kafka.consumer_group.lag") | map(select(.a.group == "billing" and .a.topic == "orders") | {p: (.a.partition | tonumber), l: num}) | sort_by(.p)) == ($b | sort_by(.partition) | map({p: .partition, l: .lag}))
			and (points("kafka.consumer_group.lag_sum") | map(select(.a.group == "analytics" and .a.topic == "orders") | num)) == [($a | map(.lag) | add)]
			and (points("kafka.consumer_group.members") | map(select(.a.group == "billing") | num)) == [2]' <<< "$last"

	es_refresh
	fields=$(es GET '/metrics-koncierge.otel-recette/_field_caps?fields=metrics.kafka.*' | jq -r '.fields | keys[]')
	echo "$fields" > "$dir/es-otel-fields.txt"
	for n in "${kafkametrics[@]}"; do
		check "collector to Elasticsearch: metrics.$n is a field of metrics-koncierge.otel-recette" "absent" grep -qxF "metrics.$n" <<< "$fields"
	done
	docs=$(es POST '/metrics-koncierge.otel-recette/_search' '{"size":1,"sort":[{"@timestamp":"desc"}],"query":{"bool":{"filter":[{"term":{"resource.attributes.koncierge.cluster":"small"}},{"term":{"attributes.topic":"orders"}},{"term":{"attributes.partition":0}},{"exists":{"field":"metrics.kafka.partition.current_offset"}}]}}}')
	echo "$docs" > "$dir/es-otel-orders-0.json"
	check "collector to Elasticsearch: orders-0 current_offset and oldest_offset equal the API" "$(jq -c '.hits.hits[0]._source.metrics' <<< "$docs")" \
		jq -e --argjson o "$(jq -c '.partitions[] | select(.id == 0)' "$dir/api-topic-orders.json")" '.hits.hits[0]._source.metrics | .["kafka.partition.current_offset"] == $o.end and .["kafka.partition.oldest_offset"] == $o.start' <<< "$docs"
	docs=$(es POST '/metrics-koncierge.otel-recette/_search' '{"size":1,"sort":[{"@timestamp":"desc"}],"query":{"bool":{"filter":[{"term":{"resource.attributes.koncierge.cluster":"small"}},{"term":{"attributes.group":"analytics"}},{"term":{"attributes.topic":"orders"}},{"term":{"attributes.partition":0}},{"exists":{"field":"metrics.kafka.consumer_group.lag"}}]}}}')
	check "collector to Elasticsearch: analytics on orders-0, kafka.consumer_group.lag equals the API" "$(jq -c '.hits.hits[0]._source.metrics' <<< "$docs")" \
		jq -e --argjson a "$(jq -c '.positions[] | select(.partition == 0)' "$dir/api-group-analytics-orders.json")" '.hits.hits[0]._source.metrics["kafka.consumer_group.lag"] == $a.lag' <<< "$docs"
}

check_counters() {
	echo "--- /metrics of Koncierge"
	local t sent
	for t in otlp elastic; do
		sent=$(mint koncierge_export_periods_sent_total $t)
		check "metrics: $t, koncierge_export_periods_sent_total > 0 ($sent)" "$sent" test "$sent" -gt 0
		eq "metrics: $t, koncierge_export_errors_total" "$(mint koncierge_export_errors_total $t)" 0
		eq "metrics: $t, koncierge_export_consecutive_errors" "$(mint koncierge_export_consecutive_errors $t)" 0
		eq "metrics: $t, koncierge_export_series_dropped_total" "$(mint koncierge_export_series_dropped_total $t)" 0
	done
	eq "metrics: elastic, koncierge_export_docs_rejected_total" "$(mint koncierge_export_docs_rejected_total elastic)" 0
	eq "metrics: elastic, koncierge_export_docs_duplicate_total" "$(mint koncierge_export_docs_duplicate_total elastic)" 0
	check "metrics: elastic, koncierge_export_docs_total counts the documents sent ($(mint koncierge_export_docs_total elastic))" "none" metric_gt koncierge_export_docs_total elastic 1000
	check "collector: the debug exporter logged the metrics it received" "no line" otel_logged
}

# check_incident: the simulated cluster demo loses the machine kafka-b (brokers
# 5 to 8) two minutes after the start and gets it back after seven. While it is
# away, what Elasticsearch and the collector hold must say what the API says: the
# brokers lost, the replicas out of the ISR, the leaders that moved, the problems.
check_incident() {
	echo "--- incident: the machine kafka-b of the cluster demo is lost (brokers 5 to 8)"
	local try at ts="" ns sum brokers topic issues docs req online lost part want seen
	xc=demo
	if ! waitfor 240 demo_machine_lost; then
		ko "incident: the machine is lost in the simulated cluster demo" "still 12 brokers after 4 minutes"
		xc=small
		return
	fi
	# The reading of the very instant of the loss does not count: its offsets, read on the topology of before, are
	# published and exported while the new topology is still being put in the history. Only a reading of offsets
	# later than the one the API showed with the loss is tried.
	seen=$(api "clusters/demo/summary" | jq -r .collection.last_offsets_at)
	waitfor 60 demo_offsets_after "$seen" || true
	for try in 1 2 3 4 5; do
		at=$(api "clusters/demo/summary" | jq -r .collection.last_offsets_at)
		[ "$at" -gt "$seen" ] || continue
		sum=$(api "clusters/demo/summary")
		brokers=$(api "clusters/demo/brokers")
		topic=$(api "clusters/demo/topics/orders")
		issues=$(api "clusters/demo/issues")
		[ "$at" = "$(api "clusters/demo/summary" | jq -r .collection.last_offsets_at)" ] || continue
		jq -e '.counts.brokers == 8' <<< "$sum" > /dev/null || continue
		ts=$(date -u -d "@$((at / 1000))" +%Y-%m-%dT%H:%M:%S).$(printf %03d $((at % 1000)))Z
		ns="${at}000000"
		if waitfor 35 es_has_ts "$ts"; then break; fi
		ts=""
	done
	if [ -z "$ts" ]; then
		ko "incident: the reading of demo during the incident is in Elasticsearch" "no period carried one of the readings tried"
		xc=small
		return
	fi
	echo "$sum" > "$dir/api-demo-summary.json"
	echo "$issues" > "$dir/api-demo-issues.json"
	online=$(jq -c '[.brokers[].id] | sort' <<< "$brokers")
	lost=$(jq -c '[.items[] | select(.kind == "machine_lost") | .focus.brokers[]] | sort' <<< "$issues")
	eq "incident: the API sees brokers $lost lost" "$lost" "[5,6,7,8]"

	docs=$(esfind koncierge-metrics koncierge.cluster "$ts")
	echo "$docs" > "$dir/es-demo-cluster.json"
	check "incident: the cluster document counts the brokers online and lost, and the problems by severity, as the API" "$(jq -c '.hits.hits[0]._source.kafka.cluster' <<< "$docs")" \
		jq -e --argjson s "$sum" --argjson i "$issues" '
			.hits.hits[0]._source.kafka.cluster as $c
			| $c.brokers_online == $s.counts.brokers and $c.brokers_lost == ([$i.items[] | select(.kind == "machine_lost") | .counts.brokers] | add)
			and $c.topics == $s.counts.topics and $c.partitions == $s.counts.partitions and $c.groups == $s.counts.groups
			and $c.problems.severe == ([$i.items[] | select(.severity == "severe")] | length) and $c.problems.warn == ([$i.items[] | select(.severity == "warn")] | length)
			and $c.problems.info == ([$i.items[] | select(.severity == "info")] | length)' <<< "$docs"

	docs=$(esfind koncierge-metrics koncierge.broker "$ts")
	echo "$docs" > "$dir/es-demo-brokers.json"
	check "incident: 12 broker documents, brokers $lost online false without disk figures, the others online" "$(jq -c '[.hits.hits[]._source.kafka.broker | {id, online}] | sort_by(.id)' <<< "$docs")" \
		jq -e --argjson on "$online" --argjson lost "$lost" '
			[.hits.hits[]._source.kafka.broker] as $b
			| ($b | length) == 12 and ($b | map(select(.online)) | map(.id) | sort) == $on and ($b | map(select(.online | not)) | map(.id) | sort) == $lost
			and all($b[] | select(.online | not); .disk == null) and all($b[] | select(.online); .disk.used_bytes != null)' <<< "$docs"

	docs=$(esfind koncierge-metrics koncierge.topic "$ts" kafka.topic.name=orders)
	check "incident: topic orders, partitions under-replicated as the API" "$(jq -c '.hits.hits[0]._source.kafka.topic' <<< "$docs")" \
		jq -e --argjson t "$(jq -c .summary <<< "$topic")" '.hits.hits[0]._source.kafka.topic.under_replicated == $t.under_replicated and $t.under_replicated > 0' <<< "$docs"

	part=$(jq -c '.partitions[] | select(.id == 0)' <<< "$topic")
	docs=$(esfind koncierge-metrics kafka.partition "$ts" kafka.topic.name=orders kafka.partition.id=0)
	echo "$docs" > "$dir/es-demo-partition-orders-0.json"
	check "incident: orders-0, a document for each of its 3 replicas, the one on the lost broker out of the ISR with no size, the new leader as the API" "$part $(jq -c '[.hits.hits[]._source.kafka.partition.partition]' <<< "$docs")" \
		jq -e --argjson a "$part" '
			[.hits.hits[]._source.kafka] as $k
			| ($k | map(.partition.partition.replica) | sort) == ($a.replicas | sort)
			and ($k | map(select(.partition.partition.insync_replica) | .partition.partition.replica) | sort) == ($a.isr | sort)
			and ($a.offline | length) > 0 and all($k[] | select(.partition.partition.replica as $r | $a.offline | index($r)); .partition.size_bytes == null)
			and ($k | map(select(.partition.partition.is_leader) | .partition.partition.replica)) == [$a.leader]
			and all($k[]; .partition.partition.leader == $a.leader and .partition.offset.newest == $a.end)
			and ($k | map(.partition.size_bytes // 0) | add) == $a.size' <<< "$docs"

	docs=$(esfind koncierge-metrics koncierge.problem "$ts")
	echo "$docs" > "$dir/es-demo-problems.json"
	check "incident: the problems (id, kind, severity, objects) are those of /issues, machine_lost:kafka-b among them" "$(jq -c '[.hits.hits[]._source.kafka.problem.id]' <<< "$docs")" \
		jq -e --argjson i "$issues" '([.hits.hits[]._source.kafka.problem | {id, kind, severity, total}] | sort_by(.id)) == ([$i.items[] | {id, kind, severity, total}] | sort_by(.id)) and any(.hits.hits[]._source.kafka.problem; .id == "machine_lost:kafka-b")' <<< "$docs"

	if ! waitfor 20 otlp_request "$ns"; then
		ko "incident (collector): the collector received the reading" "no data point dated $ns"
	else
		req=$(otlp_request "$ns")
		check "incident (collector): kafka.broker.online is 0 for brokers $lost and 1 for the others, kafka.brokers.lost is the 4 of the API" "see $dir/out/metrics.jsonl" \
			otlpjq --argjson on "$online" --argjson lost "$lost" --argjson n "$(jq -c '[.items[] | select(.kind == "machine_lost") | .counts.brokers] | add' <<< "$issues")" "$otlp_jq"'
				(points("kafka.broker.online") | map({b: (.a.broker | tonumber), v: num})) as $o
				| ($o | map(select(.v == 1) | .b) | sort) == $on and ($o | map(select(.v == 0) | .b) | sort) == $lost
				and (points("kafka.brokers.lost") | map(num)) == [$n]' <<< "$req"
		check "incident (collector): orders-0 has 3 replicas, 2 in sync and the leader of the API, orders its under-replicated partitions" "$part" \
			otlpjq --argjson a "$part" --argjson t "$(jq -c .summary <<< "$topic")" "$otlp_jq"'
				(points("kafka.partition.replicas") | map(select(.a.topic == "orders" and .a.partition == "0") | num)) == [($a.replicas | length)]
				and (points("kafka.partition.replicas_in_sync") | map(select(.a.topic == "orders" and .a.partition == "0") | num)) == [($a.isr | length)]
				and (points("kafka.partition.leader") | map(select(.a.topic == "orders" and .a.partition == "0") | num)) == [$a.leader]
				and (points("kafka.topic.under_replicated_partitions") | map(select(.a.topic == "orders") | num)) == [$t.under_replicated]' <<< "$req"
	fi

	# The journal of the changes the incident made: isr_shrunk, leader_changed...
	waitfor 90 incident_events_equal || true
	want=$(api "clusters/demo/events?limit=5000" | jq -r '[.items[] | select(.type == "isr_shrunk")] | length')
	eq "incident: the $want history events isr_shrunk of the API are each in koncierge-events" "$(demo_isr_shrunk_in_es)" "$want"
	check "incident: an isr_shrunk event carries the severity warn" "none" \
		espost_jq /koncierge-events/_search '{"size":1,"query":{"bool":{"filter":[{"term":{"kafka.cluster.name":"demo"}},{"term":{"event.type":"isr_shrunk"}}]}}}' '.hits.hits[0]._source.event.severity == "warn"'
	xc=small
}
demo_machine_lost() { api "clusters/demo/summary" | jq -e '.counts.brokers == 8'; }
demo_offsets_after() { api "clusters/demo/summary" | jq -e --argjson t "$1" '.collection.last_offsets_at > $t'; }
demo_isr_shrunk_in_es() {
	es_refresh
	es POST /koncierge-events/_search '{"size":0,"track_total_hits":true,"query":{"bool":{"filter":[{"term":{"kafka.cluster.name":"demo"}},{"term":{"event.category":"history"}},{"term":{"event.type":"isr_shrunk"}}]}}}' | jq -r .hits.total.value
}
incident_events_equal() {
	[ "$(demo_isr_shrunk_in_es)" = "$(api "clusters/demo/events?limit=5000" | jq -r '[.items[] | select(.type == "isr_shrunk")] | length')" ]
}

check_events() {
	echo "--- events: actions, audit and history reach both targets"
	act '{"kind":"topic.create","topic":"checkout.returns","partitions":6,"replication":3}' || ko "action topic.create" "refused"
	two_actions
	audit_ids > "$dir/ids-1"
	echo "waiting for the events (up to 40 s, they leave every 10 s)..."
	waitfor 40 es_has_all "$dir/ids-1" || true
	check "events: the $(wc -l < "$dir/ids-1") audit entries are each in koncierge-events once" "see $dir/ids-1" es_has_all "$dir/ids-1"
	waitfor 30 otlp_has_all "$dir/ids-1" || true
	check "events (collector): the same entries are in the log records it received" "see $dir/out/logs.jsonl" otlp_has_all "$dir/ids-1"
	es_refresh
	espost_jq /logs-koncierge.otel-recette/_search '{"size":1,"query":{"term":{"attributes.event.id":"a:'"$((audit_floor + 1))"'"}}}' '.hits.total.value >= 1' > /dev/null 2>&1 || waitfor 20 espost_jq /logs-koncierge.otel-recette/_search '{"size":1,"query":{"term":{"attributes.event.id":"a:'"$((audit_floor + 1))"'"}}}' '.hits.total.value >= 1' || true
	check "events (collector to Elasticsearch): the log record of the first entry is in logs-koncierge.otel-recette" "none" \
		espost_jq /logs-koncierge.otel-recette/_search '{"size":1,"query":{"term":{"attributes.event.id":"a:'"$((audit_floor + 1))"'"}}}' '.hits.total.value >= 1'
	# The history event of the topic that was created is read from the next capture (30 s).
	local want doc
	waitfor 60 espost_jq /koncierge-events/_search '{"size":0,"query":{"bool":{"filter":[{"term":{"kafka.cluster.name":"small"}},{"term":{"event.category":"history"}},{"term":{"event.type":"topic_created"}}]}}}' '.hits.total.value >= 1' || true
	want=$(api "clusters/$cluster/events?limit=500" | jq -r '[.items[] | select(.type == "topic_created")] | length')
	eq "events: the history events topic_created of the API are in koncierge-events" \
		"$(es POST /koncierge-events/_search '{"size":0,"track_total_hits":true,"query":{"bool":{"filter":[{"term":{"kafka.cluster.name":"small"}},{"term":{"event.category":"history"}},{"term":{"event.type":"topic_created"}}]}}}' | jq -r .hits.total.value)" "$want"
	doc=$(es POST /koncierge-events/_search '{"size":1,"query":{"term":{"event.type":"action.topic.create"}}}' | jq -c '.hits.hits[0]._source')
	echo "$doc" > "$dir/es-event-action.json"
	check "events: an action carries its dataset, message, cluster and the path of its screen" "$doc" \
		jq -e '.event.dataset == "koncierge.event" and .event.module == "koncierge" and (.message | length > 0) and .kafka.cluster.name == "small" and (.url.path | startswith("/c/small/"))' <<< "$doc"
	eq "events: no event twice in koncierge-events" "$(es_duplicates)" 0
	check "metrics: elastic, koncierge_export_events_sent_total counts them ($(mint koncierge_export_events_sent_total elastic))" "fewer" metric_gt koncierge_export_events_sent_total elastic $(($(wc -l < "$dir/ids-1") - 1))
	check "metrics: otlp, koncierge_export_events_sent_total counts them ($(mint koncierge_export_events_sent_total otlp))" "fewer" metric_gt koncierge_export_events_sent_total otlp $(($(wc -l < "$dir/ids-1") - 1))
	eq "metrics: events rejected, both targets" "$(($(mint koncierge_export_events_rejected_total elastic) + $(mint koncierge_export_events_rejected_total otlp)))" 0
}

# ---- outages ----

# gap_count: the documents of the metrics stream dated within a window (epoch
# seconds), which a period lost to an outage does not leave.
gap_count() {
	es_refresh
	es POST /koncierge-metrics/_search "$(jq -nc --arg a "$(date -u -d "@$1" +%Y-%m-%dT%H:%M:%SZ)" --arg b "$(date -u -d "@$2" +%Y-%m-%dT%H:%M:%SZ)" \
		'{size: 0, track_total_hits: true, query: {range: {"@timestamp": {gt: $a, lt: $b}}}}')" | jq -r .hits.total.value
}

outage_elastic_stopped() {
	echo "--- outage: Elasticsearch stopped 30 s (connection refused), events made meanwhile"
	local errs sent skip t0 t1 ids="$dir/ids-2"
	errs=$(mint koncierge_export_errors_total elastic)
	skip=$(mint koncierge_export_periods_skipped_total elastic)
	sent=$(mint koncierge_export_periods_sent_total elastic)
	docker stop -t 15 "$es_name" > /dev/null
	t0=$(date +%s)
	two_actions
	sleep 30
	t1=$(date +%s)
	docker start "$es_name" > /dev/null
	waitfor 180 es_up || {
		ko "es: the node is back after the outage" "no answer in 3 minutes"
		return
	}
	ok "es: the node is back after the outage"
	audit_ids > "$ids"
	waitfor 90 es_has_all "$ids" || true
	check "outage: the $(wc -l < "$ids") audit entries, those made while the node was away included, are each in koncierge-events once" "see $ids" es_has_all "$ids"
	eq "outage: no event twice in koncierge-events" "$(es_duplicates)" 0
	check "outage: the periods that could not go are counted (errors +$(($(mint koncierge_export_errors_total elastic) - errs)), skipped +$(($(mint koncierge_export_periods_skipped_total elastic) - skip)))" "no counter moved" \
		test $(($(mint koncierge_export_errors_total elastic) + $(mint koncierge_export_periods_skipped_total elastic) - errs - skip)) -ge 1
	waitfor 60 metric_gt koncierge_export_periods_sent_total elastic "$sent" || true
	check "outage: the periods go through again (sent $sent, now $(mint koncierge_export_periods_sent_total elastic))" "none" metric_gt koncierge_export_periods_sent_total elastic "$sent"
	eq "outage: consecutive errors back to 0" "$(mint koncierge_export_consecutive_errors elastic)" 0
	# A period lost is not queued: nothing is dated within the outage (the period
	# that the stop itself cut may be dated just before it).
	eq "outage: the periods lost are a gap in the time series, not a backlog (documents dated within the outage)" "$(gap_count $((t0 + 8)) $((t1 - 2)))" 0
	eq "outage: the collector's target is not affected (otlp errors)" "$(mint koncierge_export_errors_total otlp)" 0
}

outage_koncierge_restart() {
	echo "--- outage: Elasticsearch stopped, Koncierge restarted, Elasticsearch back"
	local ids="$dir/ids-3"
	docker stop -t 15 "$es_name" > /dev/null
	two_actions
	sleep 12 # the events leave to the collector, not to the node that is away
	stop_server
	ok "koncierge: stops on SIGTERM with a target away"
	start_server
	sleep 25
	check "restart: the new process counts the periods that could not go to the node ($(mint koncierge_export_errors_total elastic))" "none" metric_gt koncierge_export_errors_total elastic 0
	docker start "$es_name" > /dev/null
	waitfor 180 es_up || {
		ko "es: the node is back" "no answer in 3 minutes"
		return
	}
	audit_ids > "$ids"
	waitfor 90 es_has_all "$ids" || true
	check "restart: the $(wc -l < "$ids") audit entries (before the outage, during it, before the restart) are each in koncierge-events once" "see $ids" es_has_all "$ids"
	eq "restart: no event twice in koncierge-events" "$(es_duplicates)" 0
	eq "restart: nothing delivered before the restart is sent again (409s of the new process)" "$(mint koncierge_export_docs_duplicate_total elastic)" 0
	check "restart (collector): the entries are in the log records, at least once" "see $dir/out/logs.jsonl" otlp_has_all "$ids"
	echo "      info: $(otlp_twice) event ids reached the collector more than once (at least once is the contract)"
}

outage_collector_stopped() {
	echo "--- outage: collector stopped 20 s, events made meanwhile"
	local errs ids="$dir/ids-4"
	errs=$(mint koncierge_export_errors_total otlp)
	docker stop -t 10 "$otel_name" > /dev/null
	# The file exporter starts a new file when the collector does: keep the one it had.
	mv "$dir/out/logs.jsonl" "$dir/out/logs-before-the-outage.jsonl" 2> /dev/null || true
	two_actions
	sleep 20
	docker start "$otel_name" > /dev/null
	waitfor 60 otel_up || {
		ko "collector: back after the outage" "no answer"
		return
	}
	audit_ids > "$ids"
	waitfor 90 otlp_has_all "$ids" || true
	check "outage (collector): the $(wc -l < "$ids") audit entries are in the log records it received, at least once" "see $dir/out/logs.jsonl" otlp_has_all "$ids"
	check "outage (collector): the periods that could not go are counted (otlp errors $errs -> $(mint koncierge_export_errors_total otlp))" "unchanged" metric_gt koncierge_export_errors_total otlp "$errs"
	eq "outage (collector): the node of Elasticsearch is not affected (elastic consecutive errors)" "$(mint koncierge_export_consecutive_errors elastic)" 0
	waitfor 40 metric_eq koncierge_export_consecutive_errors otlp 0 || true
	eq "outage (collector): consecutive errors back to 0" "$(mint koncierge_export_consecutive_errors otlp)" 0
	waitfor 40 es_has_all "$ids" || true
	check "outage (collector): the events are in Elasticsearch once as well" "see $ids" es_has_all "$ids"
	echo "      info: $(otlp_twice) event ids reached the collector more than once (at least once is the contract)"
}

# A node that accepts the connection and never answers (docker pause): the slow
# target of criterion 6, for real.
outage_elastic_blackhole() {
	echo "--- outage: Elasticsearch frozen 45 s (docker pause: connections open, no answer), events made meanwhile"
	local at0 at1 worst=0 t ms rss0 rss1 skip errs ids="$dir/ids-5"
	at0=$(api "clusters/$cluster/summary" | jq -r .collection.last_offsets_at)
	rss0=$(ps -o rss= -p "$server" | tr -d ' ')
	skip=$(mint koncierge_export_periods_skipped_total elastic)
	errs=$(mint koncierge_export_errors_total elastic)
	docker pause "$es_name" > /dev/null
	two_actions
	for t in $(seq 1 9); do
		ms=$(curl -s -o /dev/null -w '%{time_total}' "$base/api/v1/clusters/$cluster/topics/clickstream" | awk '{printf "%d", $1 * 1000}')
		if [ "$ms" -gt "$worst" ]; then worst=$ms; fi
		sleep 5
	done
	at1=$(api "clusters/$cluster/summary" | jq -r .collection.last_offsets_at)
	rss1=$(ps -o rss= -p "$server" | tr -d ' ')
	check "blackhole: the Koncierge screens stay quick while a target hangs (slowest answer ${worst} ms)" "$worst ms" test "$worst" -lt 1500
	check "blackhole: the collection goes on (last offsets read $at0 -> $at1)" "stalled" test "$at1" -gt "$at0"
	check "blackhole: memory stays bounded (RSS $((rss0 / 1024)) MB -> $((rss1 / 1024)) MB)" "grew by more than 100 MB" test $((rss1 - rss0)) -lt 102400
	check "blackhole: the periods that could not go are counted (errors +$(($(mint koncierge_export_errors_total elastic) - errs)), skipped +$(($(mint koncierge_export_periods_skipped_total elastic) - skip)))" "no counter moved" \
		test $(($(mint koncierge_export_errors_total elastic) + $(mint koncierge_export_periods_skipped_total elastic) - errs - skip)) -ge 1
	docker unpause "$es_name" > /dev/null
	audit_ids > "$ids"
	waitfor 90 es_has_all "$ids" || true
	check "blackhole: the $(wc -l < "$ids") audit entries are each in koncierge-events once after the node answers again" "see $ids" es_has_all "$ids"
	eq "blackhole: no event twice in koncierge-events" "$(es_duplicates)" 0
}

# The downsampling that the lifecycle policy would do after 7 days, done now by
# hand on a backing index of the metrics stream, to see that the mapping lets it.
check_downsample() {
	echo "--- downsampling: the action of the lifecycle policy, run by hand on the metrics stream"
	if ! waitfor 120 es_up; then
		ko "downsample: the node is available" "none"
		return
	fi
	local old r
	es POST /koncierge-metrics/_rollover > /dev/null
	old=$(es GET /_data_stream/koncierge-metrics | jq -r '.data_streams[0].indices[0].index_name')
	es PUT "/$old/_settings" '{"index.blocks.write":true}' > /dev/null
	r=$(es POST "/$old/_downsample/koncierge-downsample-test" '{"fixed_interval":"1h"}')
	check "es: _downsample of a backing index of koncierge-metrics to 1h works (the warm phase of the policy)" "$(jq -c . <<< "$r")" jq -e '.acknowledged == true' <<< "$r"
	check "es: the downsampled index holds one document per series, fewer than its source" "$(es GET /koncierge-downsample-test/_count | jq -c .count) against $(es GET "/$old/_count" | jq -c .count)" \
		jq -e --argjson d "$(es GET /koncierge-downsample-test/_count | jq .count)" '. > $d and $d > 0' <<< "$(es GET "/$old/_count" | jq .count)"
}

check_secrets() {
	echo "--- secrets"
	local secret
	secret=$(cat "$dir/es.pw")
	eq "secrets: the password is not in the log of Koncierge" "$(grep -c -F -e "$secret" "$dir/koncierge.log" || true)" 0
	if [ -f "$dir/es.key" ]; then
		eq "secrets: the API key is not in the log of Koncierge" "$(grep -c -F -e "$(cat "$dir/es.key")" "$dir/koncierge.log" || true)" 0
	fi
	eq "secrets: the password is not on /metrics" "$(curl -s "$base/metrics" | grep -c -F -e "$secret" || true)" 0
	if [ -n "$otlp_token" ]; then
		eq "secrets: the token of the OTLP header file is not in the log of Koncierge" "$(grep -c -F -e "$otlp_token" "$dir/koncierge.log" || true)" 0
		eq "secrets: the token of the OTLP header file is not on /metrics" "$(curl -s "$base/metrics" | grep -c -F -e "$otlp_token" || true)" 0
	fi
	echo "      info: warnings and errors in the log of Koncierge (count, line):"
	grep -E 'level=(WARN|ERROR)' "$dir/koncierge.log" | sed -E 's/^time=[^ ]+ //' | cut -c1-200 | sort | uniq -c | sort -rn | head -n 12 | sed 's/^/        /' || true
}

# ---- run ----

main() {
	trap cleanup EXIT
	trap 'exit 130' INT TERM
	mkdir -p "$work"
	local tool v p f r
	for tool in docker jq curl python3; do command -v "$tool" > /dev/null || {
		echo "$tool is required"
		exit 2
	}; done
	[ -x "$bin" ] || {
		echo "$bin is not there: make build"
		exit 2
	}
	docker image inspect "$otel_image" > /dev/null 2>&1 || {
		echo "image $otel_image is not there (it is never pulled)"
		exit 2
	}
	local versions=("$@")
	[ ${#versions[@]} -gt 0 ] || versions=(8.19.23 9.5.5:secure)
	for v in "${versions[@]}"; do
		docker image inspect "$es_image:${v%%:*}" > /dev/null 2>&1 || {
			echo "image $es_image:${v%%:*} is not there (it is never pulled)"
			exit 2
		}
	done

	for v in "${versions[@]}"; do
		run_pass "$v"
	done

	echo
	echo "=== summary ==="
	for v in "${versions[@]}"; do
		p=0 f=0
		for r in "${rows[@]}"; do
			[ "${r%%|*}" = "$v" ] || continue
			case "${r#*|}" in PASS*) p=$((p + 1)) ;; FAIL*) f=$((f + 1)) ;; esac
		done
		printf '%-14s %3d PASS  %3d FAIL\n' "$v" "$p" "$f"
	done
	if [ "$fails" -gt 0 ]; then
		echo
		echo "failed:"
		for r in "${rows[@]}"; do
			case "$r" in *"|FAIL|"*) echo "  [${r%%|*}] ${r##*|}" ;; esac
		done
		exit 1
	fi
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
	main "$@"
fi
