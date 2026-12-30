#!/usr/bin/env bash
# The full recipe (v19, A9, criterion 5): every real pass that a reasonable delivery check can play, one after the other,
# on the images that are already here, and ONE verdict at the end. It plays what the other recette/pass-*.sh scripts play
# (they are not changed and keep their own locks, work directories and cleaning); it adds the pre-check, the order, the
# table and the exit status.
#
#   recette/pass-all.sh                          the whole list below
#   recette/pass-all.sh --dry-run                lists what would be played, checks docker and the images, launches nothing
#   recette/pass-all.sh --only groups4,kafka4    only these passes (names of the list)
#   recette/pass-all.sh --images apache/kafka:4.4.0
#                                                only these images (a comma list). A pass that takes an image is played
#                                                for each of its images that is listed; a pass that takes none (flux,
#                                                moteur, transfer, export) is played whole when one of its images is
#                                                listed. An image that no pass of the list uses is an error (status 2).
#   make recette-complete                        the same, from the Makefile
#
# What it does, in this order:
#   1. pre-check: docker answers; every image a pass needs is here (docker image inspect; images are NEVER pulled); the
#      script of each pass exists; the jars of the agents for the passes that need them; the harness of the historic bench.
#      A pass whose image, script or file is missing is a FAILURE of that pass, named in the table: it is not played and it
#      is never a silent skip. The other passes go on.
#   2. go vet -tags bench ./recette/...
#   3. the passes of the list, one at a time (the two places of bench of the machine and the lock of each bench are taken by
#      the pass scripts themselves: do not wrap this script in flock). A red pass does not stop the next ones. Each pass
#      runs at nice 15: the script of a pass that already says "nice -n 15" runs as it is (nice adds up, 15 and 15 would be
#      19), the others are wrapped. A pass that takes an image is played once per image, so the table has one row each.
#   4. the table: pass, image, duration, verdict, skipped tests, journal; then the skipped tests with their reason; then the
#      passes that are not in the full recipe (named as NOT RUN), then a check of the containers of the benches, then ONE
#      verdict. Exit status: 0 every pass played passed and nothing was left behind; 1 a failure (a pass, the vet, an image
#      missing, a container still running); 2 a wrong call, or docker unreachable; 130 interrupted (the table is printed).
#
# The journals: KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-all); one folder per run (the date), and in
# it, for each pass and image, <pass>-<tag>.out (what the pass script printed, which the table gives as the journal) and the
# folder <pass>-<tag>/ that is the KONCIERGE_PASS_DIR of that pass (its go test logs). The vet is in vet.out.
#
# Skipped tests: the lines "--- SKIP" of the logs of each pass are counted and listed with their reason. A test that is
# skipped for a reason that is only a Kafka 4 one (the consumer protocol of KIP-848: rebalance_test.go, offsets_scenarios_test.go)
# is expected on 3.9.2 and an ANOMALY on a Kafka 4 image (a test that said "not played" where it was to be): that row fails.
# The reason is read from the log of the test just before its "--- SKIP" line (heuristic: a line "...Kafka 4..." or "KIP-848").
#
# Passes that are not in the list and why are in the section "outside the full recipe" below. Two passes of track C (C8) enter
# the list by uncommenting the two lines "reading" and "recreated".
#
# Expected duration: the minutes of each line below, for one image (for the whole pass when it takes no image); the sum is
# printed by --dry-run. The figures are the ones the headers of the scripts give ("about N minutes"), or the timeout of the
# test when the header gives none (marked "timeout"): they are estimates, none was measured by this script.
#
# Test only: KC_PASS_ALL_TEST_SCRIPTS=<dir> plays <dir>/pass-*.sh in place of recette/pass-*.sh (stubs that exit 0 or 1 and write
# lines "--- SKIP" in their KONCIERGE_PASS_DIR, to see the table and the exit status without a bench). It changes nothing else.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
root=$PWD
scripts=${KC_PASS_ALL_TEST_SCRIPTS:-$root/recette}
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-all}

k39=apache/kafka:3.9.2
k44=apache/kafka:4.4.0
both="$k39 $k44"
registry=confluentinc/cp-schema-registry:7.9.1
node_exporter=prom/node-exporter:v1.8.2
es8=docker.elastic.co/elasticsearch/elasticsearch:8.19.23
es9=docker.elastic.co/elasticsearch/elasticsearch:9.5.5
otel=otel/opentelemetry-collector-contrib:latest

P_NAME=() P_SCRIPT=() P_ARG=() P_IMAGES=() P_MIN=() P_WHY=() P_OPTS=()
# add NAME "SCRIPT [fixed args]" ARGFORM "IMAGES" MINUTES "WHY" [OPTION ...]
#   ARGFORM: image (the pass takes whole images), tag (it takes the tag after the colon), - (it takes none: it is played once,
#            whole, and IMAGES only says what it needs and what the table shows).
#   OPTION:  needs:IMAGE (another image that must be here), env:NAME=VALUE (set for the pass), agents (jars of the agents of
#            the collect bench: KC_AGENTS_DIR or bench/collect/agents), harness (traffic program of the historic bench),
#            exitline (the script says nothing by its status: the last line of <pass>.out is "exit=N"), bin (needs bin/koncierge:
#            built here, in the folder of the run, and given as KONCIERGE_BIN).
add() {
	P_NAME+=("$1") P_SCRIPT+=("$2") P_ARG+=("$3") P_IMAGES+=("$4") P_MIN+=("$5") P_WHY+=("$6")
	shift 6
	P_OPTS+=("$*")
}
O_NAME=() O_TIME=() O_WHY=()
# later NAME EXPECTED_TIME "WHY": a pass outside the full recipe.
later() { O_NAME+=("$1") O_TIME+=("$2") O_WHY+=("$3"); }

# ---- the list: name, script, argument form, images, minutes, why, options --------------------------------------------------
# One image: the historic bench (bench/compose.yaml, 12 brokers of Kafka 4.4.0, make banc-up / make banc-stop) and
# the bench of the groups of Kafka 4.
add flux     "pass-flux.sh"     -     "$k44" 10 "TestRealFlow: producers as kafka-transactions.sh counts them, rack of a consumer (historic bench; timeout)" \
	needs:alpine:3.21 needs:koncierge-banc-ldap harness exitline
add moteur   "pass-moteur.sh"   -     "$k44" 30 "TestRealLeaders, TestRealHostsInRacks, TestRealMulticriteria against kafka-topics.sh (historic bench; timeout)" \
	needs:alpine:3.21 needs:koncierge-banc-ldap harness exitline
add transfer "pass-transfer.sh" -     "$k44" 10 "TestRealTransfer: the reading of a group moved to a new group, against kafka-consumer-groups.sh (historic bench; timeout)" \
	needs:alpine:3.21 needs:koncierge-banc-ldap harness exitline
add groups4  "pass-groups4.sh"  image "$k44" 4  "share and streams groups on a real Kafka 4.2+: types, members, no false problem" \
	needs:$registry
# Two versions: 3.9.2 and 4.4.0, one run per image (order of the plan of the v19).
add kafka4     "pass-kafka4.sh"     image "$both" 20 "Kafka 4: loss of a broker or of a controller, metadata.version, quorum" \
	needs:$k44
add meta       "pass-meta.sh"       image "$both" 15 "log of the metadata: exact dates of the events, the controller section, the rights of the reader"
add clusterid  "pass-clusterid.sh"  tag   "$both" 20 "guard of the identifier of the cluster: another cluster at the same address"
add offsets    "pass-offsets.sh"    image "$both" 17 "stream of __consumer_offsets: exact dates of commits, rebalances and departures, CPU"
add stuck      "pass-stuck.sh"      image "$both" 14 "stuck group, steps back and speed of the consumers"
add rebalance  "pass-rebalance.sh"  image "$both" 9  "loops and long rebalances"
add retention  "pass-retention.sh"  image "$both" 25 "corridor of the retention, Kafka itself as the oracle"
add topics     "pass-topics.sh"     image "$both" 15 "last write, producers, silent topic, purge rate"
add behind     "pass-behind.sh"     image "$both" 14 "groups behind: bursts, a consumer that keeps up and one that does not"
add groups     "pass-groups.sh"     image "$both" 12 "lag and activity of a group, window of 5 minutes"
add share      "pass-share.sh"      tag   "$both" 3  "share groups against DescribeShareGroupOffsets (4 minutes on 4.4.0, 2 on 3.9.2)"
add certs      "pass-certs.sh"      image "$both" 5  "certificates about to expire, one that ends during the run"
add security   "pass-security.sh"   image "$both" 2  "SASL PLAIN and SCRAM, TLS, ACLs: the refusals of a restricted account"
add gov        "pass-gov.sh"        image "$both" 3  "governance with a real OpenLDAP" \
	needs:koncierge-banc-ldap
add collect    "pass-collect.sh"    image "$both" 20 "metrics of the brokers and of the hosts, agents read as the oracle (12 minutes, plus 8 of trials)" \
	needs:$node_exporter agents
add eco        "pass-eco.sh"        image "$both" 17 "ecosystem: Schema Registry, Connect, mirror, Streams (three tests of 3 minutes and one of 8)" \
	needs:$registry
add parts      "pass-parts.sh"      image "$both" 20 "partitions on an axis of time (a few minutes; timeout)"
add versions   "pass-versions.sh"   tag   "$both" 20 "stream of __consumer_offsets on each version; KC_VERSIONS_KEEP=0 so that the recordings of git are not rewritten (timeout)" \
	env:KC_VERSIONS_KEEP=0
add alertdelay "pass-alertdelay.sh" image "$both" 8  "S13: delay between the stop of a broker and the notification" \
	needs:$node_exporter agents
add alertmodel "pass-alertmodel.sh" image "$both" 15 "alert events and ACLs followed; RELATIVE_ON=- leaves out the rule against the hour before (115 more minutes)" \
	env:RELATIVE_ON=-
# C8 (track C) turns these two on: the scripts recette/pass-reading.sh and recette/pass-recreated.sh. C8 gives their real
# minutes. A script that is absent is a named failure, not a skip.
add reading   "pass-reading.sh"   image "$both" 8  "incomplete reading: brokers paused, restarted or slowed under a flood of topics, no plan computed on it (7 minutes and a half measured on 3.9.2)"
add recreated  "pass-recreated.sh"  image "$both" 10 "topic recreated, consumer still attached: told after the grace, a group that just joined and the Java clients are not, a restart ends it"
# Modes of a script that its default run does not play: not in the list (to add, one line each, the mode is a fixed argument):
# add alertdelay-s12     "pass-alertdelay.sh s12"        image "$both" 15 "S12: delay after a producer stops"
# add offsets-downtime   "pass-offsets.sh downtime"      image "$both" 5  "Koncierge killed during an incident, started again on its data"
# add security-mtls      "pass-security.sh mtls"         image "$both" 2  "principals that come from client certificates"
# add meta-dedicated     "pass-meta.sh dedicated"        image "$both" 15 "dedicated KRaft controller (estimate)"
# add meta-dedicated3    "pass-meta.sh dedicated3"       image "$k44"  15 "three dedicated controllers (estimate)"
# The proofs of the v21, one mode each.
add meta-downtime    "pass-meta.sh downtime"    image "$both" 4  "Koncierge stopped during an incident with the log of the metadata: the gap is told, the limit T3.3 is asserted"
add meta-tls         "pass-meta.sh tls"         image "$both" 3  "the log of the metadata through a TLS listener of the controllers"
add meta-mtls        "pass-meta.sh mtls"        image "$both" 3  "the same with a client certificate required; refused without it"
add stuck-tx         "pass-stuck.sh tx"         image "$both" 9  "a consumer behind a real transaction left open is not stuck; a witness is"
add parts-throttle   "pass-parts.sh throttle"   image "$both" 30 "the throttle of a job on a topic of 2,000 partitions, read in Kafka while it works"
add offsets-partial  "pass-offsets.sh partial"  image "$both" 2  "a reset of several groups with one refused by an ACL, then the restoration"
add certs-three      "pass-certs.sh three"      image "$both" 4  "three brokers with their own certificates; the authority replaced without a restart"
add gov-tls          "pass-gov.sh tls"          image "$both" 1  "the directory over LDAPS and StartTLS, an unknown authority refused" \
	needs:koncierge-banc-ldap
add eco-debezium     "pass-eco.sh debezium"     image "$both" 3  "a real third-party connector with a secret: Debezium on Postgres" \
	needs:quay.io/debezium/connect:3.3 needs:pgvector/pgvector:0.8.7-pg18-trixie
add engines          "pass-engines.sh"          image "$both" 11 "a Flink job and a Spark query read a topic: what Kafka holds of them and what Koncierge says" \
	needs:flink:1.20-java17 needs:apache/spark:4.0.1
# One Elasticsearch image, then the export to Elasticsearch and to a collector of OTLP (two passes, 8.19.23 and 9.5.5:secure).
add elastic  "pass-elastic.sh"  image "$es8"        6  "export to a real Elasticsearch 8.19 with its security on: HTTPS, templates, lifecycle"
add export   "pass-export.sh 8.19.23 9.5.5:secure" - "$es8 $es9" 20 "export to Elasticsearch and to a collector of OTLP, two versions (10 minutes each), outages included" \
	needs:$otel bin

# ---- outside the full recipe ---------------------------------------------------------------------------------------------
later kafka     "11 h"      "TestRealScale: 25,000 to 100,000 partitions on 12 brokers, timeout 11 h; needs 48 GB and vm.max_map_count; a night of its own"
later placement "6 h"       "TestRealPlacement at scale, timeout 6 h; same bench and same needs as kafka"
later heavy     "3 to 5 h"  "12 brokers at 100,080 partitions (KONCIERGE_HEAVY), with the marks cost and placement after it"
later storage   "7 to 24 h" "the load pass: 15 or 36 simulated days (KONCIERGE_PASS_DAYS), bench stopped; a night or a day of its own"
later backup    "6 h"       "backup of the large base: needs the base that the storage pass left in KONCIERGE_PASS_DIR, so it follows storage"
later fulldisk  "40 min"    "the full disk, an experiment of the v18 whose verdicts are read one by one (four tests, one of 12 minutes): run on its own"

# ---- arguments -----------------------------------------------------------------------------------------------------------
usage() {
	cat >&2 << 'EOF'
usage: recette/pass-all.sh [--dry-run] [--only name[,name]] [--images image[,image]]
  --dry-run   list what would be played, check docker and the images, launch nothing
  --only      only these passes (the names of the list; --dry-run shows them)
  --images    only these images
the header of the script says the rest
EOF
	exit "${1:-2}"
}
dry=0
only=""
imgsel=""
while [ $# -gt 0 ]; do
	case "$1" in
		--dry-run) dry=1 ;;
		--only | --images)
			[ $# -ge 2 ] || {
				echo "$1 needs a value" >&2
				usage
			}
			if [ "$1" = --only ]; then only=$2; else imgsel=$2; fi
			shift
			;;
		--only=*) only=${1#*=} ;;
		--images=*) imgsel=${1#*=} ;;
		-h | --help) usage 0 ;;
		*)
			echo "unknown argument: $1" >&2
			usage
			;;
	esac
	shift
done

in_list() { # item "a,b,c"
	local x
	for x in ${2//,/ }; do [ "$x" = "$1" ] && return 0; done
	return 1
}
has_opt() { [[ " ${P_OPTS[$1]} " == *" $2 "* ]]; } # pass-index option

if [ -n "$only" ]; then
	for n in ${only//,/ }; do
		found=0
		for p in "${P_NAME[@]}"; do [ "$p" = "$n" ] && found=1; done
		if [ $found -eq 0 ]; then
			outside=""
			for p in "${O_NAME[@]}"; do [ "$p" = "$n" ] && outside=" (it is outside the full recipe: see the end of the list)"; done
			echo "--only: no pass named $n$outside; the names: ${P_NAME[*]}" >&2
			exit 2
		fi
	done
fi
if [ -n "$imgsel" ]; then
	for im in ${imgsel//,/ }; do
		found=0
		for list in "${P_IMAGES[@]}"; do [[ " $list " == *" $im "* ]] && found=1; done
		if [ $found -eq 0 ]; then
			echo "--images: no pass of the list uses the image $im" >&2
			exit 2
		fi
	done
fi

# ---- the tasks: one per pass and image ---------------------------------------------------------------------------------------
T_PASS=() T_IMAGE=() T_PRE=()
filtered=()
for i in "${!P_NAME[@]}"; do
	name=${P_NAME[$i]}
	if [ -n "$only" ] && ! in_list "$name" "$only"; then
		filtered+=("$name")
		continue
	fi
	read -ra imgs <<< "${P_IMAGES[$i]}"
	sel=()
	for im in "${imgs[@]}"; do
		if [ -z "$imgsel" ] || in_list "$im" "$imgsel"; then sel+=("$im"); fi
	done
	if [ ${#sel[@]} -eq 0 ]; then
		filtered+=("$name")
		continue
	fi
	if [ "${P_ARG[$i]}" = - ]; then
		T_PASS+=("$i")
		T_IMAGE+=("${imgs[*]}")
	else
		for im in "${sel[@]}"; do
			T_PASS+=("$i")
			T_IMAGE+=("$im")
		done
	fi
done
if [ ${#T_PASS[@]} -eq 0 ]; then
	echo "nothing to play: --only and --images leave no pass" >&2
	exit 2
fi

fmt_min() { # minutes
	if [ "$1" -ge 60 ]; then printf '%d h %02d min' $(($1 / 60)) $(($1 % 60)); else printf '%d min' "$1"; fi
}
fmt_dur() { # seconds
	if [ "$1" -ge 3600 ]; then
		printf '%dh%02dm%02ds' $(($1 / 3600)) $((($1 % 3600) / 60)) $(($1 % 60))
	elif [ "$1" -ge 60 ]; then
		printf '%dm%02ds' $(($1 / 60)) $(($1 % 60))
	else printf '%ds' "$1"; fi
}
short() { echo "${1##*/}"; } # image without its registry path
task_label() { # task-index -> the image(s) as the table shows them
	local x
	if [ "${P_ARG[${T_PASS[$1]}]}" = - ]; then
		for x in ${T_IMAGE[$1]}; do short "$x"; done | paste -sd, -
	else short "${T_IMAGE[$1]}"; fi
}

# The command line of a task: sets cmd_script, cmd_args (array), cmd_env (array), cmd_wrap (array).
task_command() { # task-index run-dir
	local t=$1 dir=$2 i=${T_PASS[$1]} im=${T_IMAGE[$1]} o
	local sc
	read -ra sc <<< "${P_SCRIPT[$i]}"
	cmd_script=${sc[0]}
	cmd_args=("${sc[@]:1}")
	case "${P_ARG[$i]}" in
		image) cmd_args+=("$im") ;;
		tag) cmd_args+=("${im##*:}") ;;
	esac
	cmd_env=("KONCIERGE_PASS_DIR=$dir")
	for o in ${P_OPTS[$i]}; do
		case "$o" in
			env:*) cmd_env+=("${o#env:}") ;;
			bin) cmd_env+=("KONCIERGE_BIN=$run/koncierge") ;;
		esac
	done
	cmd_wrap=(nice -n 15)
	if [ -f "$scripts/$cmd_script" ] && grep -q 'nice -n' "$scripts/$cmd_script"; then cmd_wrap=(); fi
}
task_id() { # task-index -> pass-tag
	local i=${T_PASS[$1]}
	if [ "${P_ARG[$i]}" = - ]; then echo "${P_NAME[$i]}"; else echo "${P_NAME[$i]}-${T_IMAGE[$1]##*:}"; fi
}

# ---- the list, as it will be played ---------------------------------------------------------------------------------------
total=0
for t in "${!T_PASS[@]}"; do total=$((total + P_MIN[T_PASS[t]])); done
echo "=== full recipe: ${#T_PASS[@]} runs, about $(fmt_min $total) expected (estimates, see the header) ==="
printf '%-3s %-10s %-28s %9s  %s\n' '#' PASS IMAGE EXPECTED WHY
for t in "${!T_PASS[@]}"; do
	i=${T_PASS[$t]}
	printf '%-3s %-10s %-28s %9s  %s\n' "$((t + 1))" "${P_NAME[$i]}" "$(task_label "$t")" "$(fmt_min "${P_MIN[$i]}")" "${P_WHY[$i]}"
done
if [ ${#filtered[@]} -gt 0 ]; then echo "left out by --only/--images: ${filtered[*]}"; fi
echo
echo "=== outside the full recipe (named as NOT RUN in the table) ==="
for k in "${!O_NAME[@]}"; do printf '%-10s %9s  %s\n' "${O_NAME[$k]}" "${O_TIME[$k]}" "${O_WHY[$k]}"; done

# ---- pre-check: docker, images, scripts, files ------------------------------------------------------------------------------
echo
echo "=== pre-check ==="
if ! docker info > /dev/null 2>&1; then
	echo "FAIL docker is not reachable (docker info)"
	exit 2
fi
echo "docker: reachable"
declare -A HAVE=()
have() {
	if [ -z "${HAVE[$1]:-}" ]; then
		if docker image inspect "$1" > /dev/null 2>&1; then HAVE[$1]=yes; else HAVE[$1]=no; fi
	fi
	[ "${HAVE[$1]}" = yes ]
}
agents_dir=${KC_AGENTS_DIR:-bench/collect/agents}
for t in "${!T_PASS[@]}"; do
	i=${T_PASS[$t]}
	pre=""
	read -ra sc <<< "${P_SCRIPT[$i]}"
	[ -f "$scripts/${sc[0]}" ] || pre+="script absent: ${scripts#"$root"/}/${sc[0]}; "
	need=()
	if [ "${P_ARG[$i]}" = - ]; then read -ra need <<< "${P_IMAGES[$i]}"; else need=("${T_IMAGE[$t]}"); fi
	for o in ${P_OPTS[$i]}; do
		case "$o" in
			needs:*) need+=("${o#needs:}") ;;
			agents)
				jars=""
				for jar in jmx_prometheus_javaagent-1.0.1.jar jolokia-agent-1.7.2.jar jolokia-agent-2.6.3.jar; do
					[ -f "$agents_dir/$jar" ] || jars+=" $jar"
				done
				[ -z "$jars" ] || pre+="agent jar(s) missing from $agents_dir (KC_AGENTS_DIR):$jars; "
				;;
			harness)
				if [ ! -x /tmp/kc-harness ] && [ ! -d "${KAFKABEAT:-}" ]; then
					pre+="traffic harness missing: /tmp/kc-harness, and no kafkabeat checkout (KAFKABEAT) to build it; "
				fi
				;;
		esac
	done
	for im in "${need[@]}"; do
		have "$im" || pre+="image not here: $im; "
	done
	T_PRE+=("${pre%; }")
done
nfail=0
for t in "${!T_PASS[@]}"; do
	if [ -n "${T_PRE[$t]}" ]; then
		nfail=$((nfail + 1))
		printf 'FAIL %s [%s]: %s\n' "${P_NAME[${T_PASS[$t]}]}" "$(task_label "$t")" "${T_PRE[$t]}"
	fi
done
if [ $nfail -eq 0 ]; then echo "every image, script and file is here"; fi

if [ $dry -eq 1 ]; then
	echo
	echo "=== dry run: what would be launched ==="
	run="<run folder>"
	echo "go vet -tags bench ./recette/..."
	for t in "${!T_PASS[@]}"; do
		if [ -n "${T_PRE[$t]}" ]; then
			echo "(not launched, FAIL at the pre-check) $(task_id "$t")"
			continue
		fi
		task_command "$t" "$run/$(task_id "$t")"
		printf 'env %s %sbash recette/%s %s\n' "${cmd_env[*]}" "${cmd_wrap[*]:+${cmd_wrap[*]} }" "$cmd_script" "${cmd_args[*]:-}"
	done
	echo
	echo "dry run: ${#T_PASS[@]} runs, $nfail of them would FAIL at the pre-check, nothing launched"
	[ $nfail -eq 0 ] || exit 1
	exit 0
fi

# ---- the run ---------------------------------------------------------------------------------------------------------------
bench_containers() { # name|state of the containers of the benches: kc-*, or started from the bench/ of this tree
	docker ps -a --format '{{.Names}}|{{.State}}|{{.Label "com.docker.compose.project.working_dir"}}' 2> /dev/null |
		awk -F'|' -v dir="$root/bench" '$1 ~ /^kc-/ || index($3, dir) == 1 { print $1 "|" $2 }' | sort
}
baseline=$(bench_containers) # name|state at the start: a bench that was stopped then and runs at the end is as much left behind as a new one
run="$work/$(date +%Y%m%d-%H%M%S)"
mkdir -p "$run"
echo
echo "the journals of this run: $run"

R_PASS=() R_IMAGE=() R_SECS=() R_VERDICT=() R_SKIPS=() R_NOTE=()
SKIP_LINES=()
rc=0
reported=0
interrupted=0
t_start=$SECONDS

row() { # pass image seconds verdict skips note
	R_PASS+=("$1") R_IMAGE+=("$2") R_SECS+=("$3") R_VERDICT+=("$4") R_SKIPS+=("$5") R_NOTE+=("$6")
}

# Lines "--- SKIP" of the logs under a folder: "test<TAB>reason", the reason being the last line of log of that test
# (tests are told by the markers "=== RUN" and "=== NAME", which also hold for subtests).
scan_skips() { # folder
	local f
	while IFS= read -r f; do
		awk '
			/^=== (RUN|NAME|CONT) / { cur = $3; next }
			/_test\.go:[0-9]+: / { line = $0; sub(/^ +/, "", line); reason[cur] = line }
			/^ *--- SKIP: / { print $3 "\t" reason[$3] }
		' "$f"
	done < <(find "$1" -type f \( -name '*.log' -o -name '*.out' \) 2> /dev/null | sort)
}

report() {
	local k n pass_n=0 fail_n=0 running_n=0 name state was
	echo
	echo "=== table ==="
	printf '%-11s %-26s %-12s %-8s %-5s %s\n' PASS IMAGE TIME VERDICT SKIPS JOURNAL
	for k in "${!R_PASS[@]}"; do
		printf '%-11s %-26s %-12s %-8s %-5s %s\n' "${R_PASS[$k]}" "${R_IMAGE[$k]}" "$(fmt_dur "${R_SECS[$k]}")" "${R_VERDICT[$k]}" "${R_SKIPS[$k]}" "${R_NOTE[$k]}"
		if [ "${R_VERDICT[$k]}" = PASS ]; then pass_n=$((pass_n + 1)); else fail_n=$((fail_n + 1)); fi
	done
	for k in "${!O_NAME[@]}"; do
		printf '%-11s %-26s %-12s %-8s %-5s %s\n' "${O_NAME[$k]}" - "(${O_TIME[$k]})" "NOT RUN" - "outside the full recipe: ${O_WHY[$k]}"
	done
	if [ ${#SKIP_LINES[@]} -gt 0 ]; then
		echo
		echo "=== skipped tests (a skip on 3.9.2 for Kafka 4 is expected; on a Kafka 4 image it fails the row) ==="
		printf '%s\n' "${SKIP_LINES[@]}"
	fi
	if [ $interrupted -eq 1 ]; then
		echo
		echo "INTERRUPTED: the passes after the last row of the table were not played"
	fi
	echo
	echo "=== containers of the benches left behind (new since the start, or running now and stopped at the start; nothing is killed here) ==="
	n=0
	while IFS='|' read -r name state; do
		[ -n "$name" ] || continue
		was=$(awk -F'|' -v n="$name" '$1 == n { print $2; exit }' <<< "$baseline")
		# known at the start and not started since (it was running, or it is not running now): nothing to say
		if [ -n "$was" ] && { [ "$was" = running ] || [ "$state" != running ]; }; then continue; fi
		n=$((n + 1))
		if [ -n "$was" ]; then echo "  $name ($state, was $was at the start)"; else echo "  $name ($state)"; fi
		if [ "$state" = running ]; then
			running_n=$((running_n + 1))
			echo "    still running: docker rm -f $name   (make banc-stop for the historic bench, which stays stopped, not removed)"
		fi
	done < <(bench_containers)
	[ $n -gt 0 ] || echo "  none"
	echo
	echo "=== verdict ($(fmt_dur $((SECONDS - t_start))) in all, ${#R_PASS[@]} runs: $pass_n PASS, $fail_n FAIL, $running_n container(s) still running, ${#O_NAME[@]} passes NOT RUN outside the full recipe) ==="
	if [ -n "$only$imgsel" ]; then echo "(a partial run: ${only:+--only $only }${imgsel:+--images $imgsel})"; fi
	if [ $interrupted -eq 1 ]; then
		rc=130
		echo "INTERRUPTED"
	elif [ $fail_n -gt 0 ] || [ $running_n -gt 0 ]; then
		rc=1
		echo "FAIL"
	else
		rc=0
		echo "PASS"
	fi
}
on_exit() {
	local status=$?
	if [ $reported -eq 0 ]; then
		reported=1
		report || true
		[ $status -ne 0 ] || status=$rc
	fi
	exit $status
}
trap on_exit EXIT
cur_active=0 cur_name="" cur_label="" cur_start=0 cur_out=""
on_signal() {
	interrupted=1
	if [ $cur_active -eq 1 ]; then
		cur_active=0
		row "$cur_name" "$cur_label" $((SECONDS - cur_start)) INTERRUPTED 0 "$cur_out"
	fi
	exit 130
}
trap on_signal INT TERM

echo
echo "=== go vet -tags bench ./recette/... ==="
start=$SECONDS
if nice -n 15 go vet -tags bench ./recette/... > "$run/vet.out" 2>&1; then
	row vet - $((SECONDS - start)) PASS 0 "$run/vet.out"
	echo "ok"
else
	head -n 20 "$run/vet.out"
	row vet - $((SECONDS - start)) FAIL 0 "$run/vet.out"
fi

# bin/koncierge for the passes that need it: built here, from the tree that is being checked, so that a stale binary is not played.
need_bin=0
for t in "${!T_PASS[@]}"; do
	if [ -z "${T_PRE[$t]}" ] && has_opt "${T_PASS[$t]}" bin; then need_bin=1; fi
done
build_failed=""
if [ $need_bin -eq 1 ]; then
	echo
	echo "=== build of the binary for the passes that need it ==="
	if CGO_ENABLED=0 nice -n 15 go build -trimpath -o "$run/koncierge" ./cmd/koncierge > "$run/build.out" 2>&1; then
		echo "ok: $run/koncierge"
	else
		head -n 20 "$run/build.out"
		build_failed="the build of the binary failed: $run/build.out"
	fi
fi

for t in "${!T_PASS[@]}"; do
	i=${T_PASS[$t]}
	name=${P_NAME[$i]}
	im=${T_IMAGE[$t]}
	label=$(task_label "$t")
	id=$(task_id "$t")
	pre=${T_PRE[$t]}
	if [ -z "$pre" ] && has_opt "$i" bin && [ -n "$build_failed" ]; then pre=$build_failed; fi
	if [ -n "$pre" ]; then
		echo
		echo "=== $id: FAIL, not played: $pre ==="
		row "$name" "$label" 0 FAIL 0 "$pre"
		continue
	fi
	dir="$run/$id"
	out="$run/$id.out"
	mkdir -p "$dir"
	task_command "$t" "$dir"
	echo
	echo "=== $id ($(fmt_min "${P_MIN[$i]}") expected) ==="
	start=$SECONDS
	cur_active=1 cur_name=$name cur_label=$label cur_start=$start cur_out=$out
	set +e
	env "${cmd_env[@]}" "${cmd_wrap[@]}" bash "$scripts/$cmd_script" "${cmd_args[@]}" 2>&1 | tee "$out"
	status=${PIPESTATUS[0]}
	set -e
	cur_active=0
	secs=$((SECONDS - start))
	note=$out
	if has_opt "$i" exitline; then
		# These scripts write the status of their tests on the last line of their output, then stop the bench: that line is the one read.
		last=$(tail -n 1 "$dir/$name.out" 2> /dev/null || true)
		if [[ "$last" =~ ^exit=([0-9]+)$ ]]; then
			status=${BASH_REMATCH[1]}
		else
			status=1
			note="no line exit=N at the end of $dir/$name.out; $out"
		fi
	fi
	nskips=0
	anomalies=0
	kafka4=0
	if [[ "${im##*:}" =~ ^([4-9]|[1-9][0-9])\. ]]; then kafka4=1; fi
	while IFS=$'\t' read -r test reason; do
		[ -n "$test" ] || continue
		nskips=$((nskips + 1))
		flag=""
		if [[ "$reason" =~ Kafka\ 4|KIP-848 ]]; then
			if [ $kafka4 -eq 1 ]; then
				anomalies=$((anomalies + 1))
				flag=" ANOMALY (Kafka 4 only, on a Kafka 4 image)"
			else
				flag=" (Kafka 4 only: expected on this image)"
			fi
		fi
		SKIP_LINES+=("  $id: $test: ${reason:-no reason found in the log}$flag")
	done < <(scan_skips "$dir")
	verdict=PASS
	if [ "$status" -ne 0 ]; then
		verdict=FAIL
		note="exit $status; $note"
	fi
	if [ $anomalies -gt 0 ]; then
		verdict=FAIL
		note="$anomalies test(s) skipped for Kafka 4 only on a Kafka 4 image; $note"
	fi
	echo "=== $id: $verdict ($(fmt_dur $secs), $nskips skipped) ==="
	row "$name" "$label" "$secs" "$verdict" "$nskips" "$note"
done

reported=1
report
exit $rc
