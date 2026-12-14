#!/usr/bin/env bash
# v36 (lot 1): the pass of the lab. Koncierge reads the Docker lab (lab/compose.yaml, 3 KRaft brokers) while
# lab/scenario.sh provokes incidents, and the problems served by the API must rise and then fall:
#   - group:  group-stalls   -> the problem stopped_with_lag rises (the stopped consumer leaves its group: no member, so not group_stuck);    group-recovers -> it falls;
#   - broker: broker-down    -> the problem broker_lost rises;     broker-back    -> it falls;
#   - disk:   disk-fills     -> the problem disk_full rises (broker 3, 85 %);  disk-frees -> it falls.
#   - unbalance: unbalance   -> topic lab-uneven on brokers 1 and 2 only; the preview of a rebalance of the cluster (POST .../actions/plan) is not empty,
#     the rebalance runs (POST .../actions/execute, job under .../moves/<id>) and ends, and the topic then lies on the 3 brokers.
#   Before any incident, a check at rest: neither disk_full nor disk_imbalance is raised.
#
#   recette/pass-lab.sh [--down] [group|broker|disk|unbalance ...]      default: every check
#
# Needs docker, Go, jq, curl and python3. The script starts the lab (scenario.sh up), builds the binary in a temporary directory (nice),
# starts "koncierge serve" on a free port with a copy of lab/koncierge.yaml (listen and data_dir changed in the copy,
# the data directory is emptied at each run), and waits for the first collection. Whatever happens, at the end it
# stops the Koncierge it started (by its PID) and puts the lab back in its nominal state (broker-back,
# group-recovers). With KC_URL=http://127.0.0.1:8090 the checks aim at a Koncierge that already runs (the container of
# "scenario.sh up-all"): nothing is built or served; --down then erases that container and its data too. It does not stop the lab, unless --down is given (scenario.sh down: containers and data erased).
# Exit status 0 when every check is OK; the first failure stops the pass ("ECHEC <check> : <reason>").
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
cluster=lab
wait_rise=${KONCIERGE_LAB_WAIT_RISE:-420}   # seconds, per problem to rise
wait_fall=${KONCIERGE_LAB_WAIT_FALL:-300}   # seconds, per problem to fall
wait_quiet=${KONCIERGE_LAB_QUIET:-240}     # seconds watched after a return to normal: no growing_lag (0: not watched)

down=0
checks=()
for a in "$@"; do
	case "$a" in
		--down) down=1 ;;
		group | broker | disk | unbalance) checks+=("$a") ;;
		*) echo "usage: $0 [--down] [group|broker|disk|unbalance ...]"; exit 2 ;;
	esac
done
if [ ${#checks[@]} -eq 0 ]; then checks=(group broker disk unbalance); fi
kc_url=${KC_URL:-}   # a Koncierge that already runs (the container of "scenario.sh up-all"): no build, no serve
kc_url=${kc_url%/}
needs="docker go jq curl python3"
if [ -n "$kc_url" ]; then needs="docker jq curl"; fi
for c in $needs; do command -v "$c" > /dev/null || { echo "missing command: $c"; exit 2; }; done

work=$(mktemp -d /tmp/kc-lab-pass.XXXXXX)
pid=""
cleanup() {
	local status=$?
	trap - EXIT
	if [ -n "$pid" ] && kill -0 "$pid" 2> /dev/null; then kill "$pid" 2> /dev/null || true; wait "$pid" 2> /dev/null || true; fi
	if [ -n "${lab_up:-}" ]; then
		lab/scenario.sh broker-back > /dev/null 2>&1 || true
		lab/scenario.sh group-recovers > /dev/null 2>&1 || true
		lab/scenario.sh disk-frees > /dev/null 2>&1 || true
		lab/scenario.sh unbalance-reset > /dev/null 2>&1 || true
	fi
	if [ $down -eq 1 ]; then lab/scenario.sh down > /dev/null 2>&1 || true; echo "lab stopped"; fi
	if [ $status -ne 0 ] && [ -z "$kc_url" ]; then echo "koncierge log: $work/koncierge.log"; else rm -rf "$work"; fi
	if [ $status -ne 0 ] && [ -n "$kc_url" ]; then echo "koncierge log: docker compose -f lab/compose.yaml --profile koncierge logs koncierge"; fi
	exit $status
}
trap cleanup EXIT

fail() { echo "ÉCHEC $1 : $2"; exit 1; }

# The ids of the problems of the cluster, one per line. Fails when the API does not answer: no answer is not "no problem".
issues() {
	local j
	j=$(curl -fsS --max-time 10 "$base/api/v1/clusters/$cluster/issues" 2> /dev/null) || return 1
	echo "$j" | jq -r '.items[]?.kind'
}
# alive <check>: the Koncierge of the pass still runs.
alive() {
	if [ -n "$kc_url" ]; then
		curl -fsS --max-time 10 "$base/healthz" > /dev/null 2>&1 || fail "$1" "koncierge at $base does not answer"
	else
		kill -0 "$pid" 2> /dev/null || fail "$1" "koncierge stopped (see the log)"
	fi
}
# wait_issue <check> <kind> <up|down> <seconds>: polls every 3 s until the kind is present (up) or absent (down).
wait_issue() {
	local check=$1 kind=$2 want=$3 limit=$4 t0=$SECONDS
	echo "  waiting for $kind to go $want (at most $limit s)"
	while [ $((SECONDS - t0)) -lt "$limit" ]; do
		local got
		if got=$(issues); then
			if echo "$got" | grep -qx "$kind"; then [ "$want" = up ] && { echo "  $kind $want after $((SECONDS - t0)) s"; return 0; }
			else [ "$want" = down ] && { echo "  $kind $want after $((SECONDS - t0)) s"; return 0; }; fi
		else alive "$check"; fi
		sleep 3
	done
	fail "$check" "$kind did not go $want within $limit s"
}

# quiet <check> <seconds>: after the return to normal, no growing_lag may show while the lags fall back (the noise of 0.35).
quiet() {
	local check=$1 limit=$2 t0=$SECONDS
	[ "$limit" -gt 0 ] || return 0
	echo "  watching for $limit s: no growing_lag after the return"
	while [ $((SECONDS - t0)) -lt "$limit" ]; do
		local got
		if ! got=$(issues); then alive "$check"
		elif echo "$got" | grep -qx growing_lag; then
			curl -fsS --max-time 10 "$base/api/v1/clusters/$cluster/issues" | jq -c '.items[] | select(.kind == "growing_lag")' | cut -c1-600 | sed 's/^/  /' || true
			fail "$check" "growing_lag raised $((SECONDS - t0)) s after the return to normal"
		fi
		sleep 5
	done
}

check_group() {
	lab/scenario.sh group-stalls > /dev/null
	wait_issue group stopped_with_lag up "$wait_rise"
	lab/scenario.sh group-recovers > /dev/null
	wait_issue group stopped_with_lag down "$wait_fall"
	quiet group "$wait_quiet"
	echo "OK group"
}
check_broker() {
	lab/scenario.sh broker-down > /dev/null
	wait_issue broker broker_lost up "$wait_rise"
	lab/scenario.sh broker-back > /dev/null
	wait_issue broker broker_lost down "$wait_fall"
	quiet broker "$wait_quiet"
	echo "OK broker"
}

check_disk() {
	lab/scenario.sh disk-fills | sed 's/^/  /'
	wait_issue disk disk_full up 300
	lab/scenario.sh disk-frees > /dev/null
	wait_issue disk disk_full down 180
	echo "OK disk"
}

# post <path> <json>: POST on the cluster API, the body of the answer on stdout (fails on an HTTP error).
post() { curl -fsS --max-time 30 -H 'Content-Type: application/json' -X POST -d "$2" "$base/api/v1/clusters/$cluster/$1"; }

# Brokers holding a replica of lab-uneven, sorted, on one line (empty when the API does not know the topic).
uneven_brokers() { curl -fsS --max-time 10 "$base/api/v1/clusters/$cluster/topics/lab-uneven" 2> /dev/null | jq -r '[.partitions[].replicas[]] | unique | join(",")' 2> /dev/null || true; }

# At rest no disk problem is raised. A pass cut during the disk check leaves disk_full for a minute (Kafka frees the
# files of the deleted topic after a delay): it is given the time to fall.
check_rest() {
	# A Koncierge that kept its state (KC_URL: the volume of the container) may still hold the problems of a pass that was cut.
	wait_issue rest stopped_with_lag down 180
	wait_issue rest broker_lost down 180
	wait_issue rest disk_full down 180
	wait_issue rest disk_imbalance down 60
	echo "OK rest"
}
check_unbalance() {
	lab/scenario.sh unbalance > /dev/null
	local t0=$SECONDS
	until [ "$(uneven_brokers)" = "1,2" ]; do
		[ $((SECONDS - t0)) -lt 120 ] || fail unbalance "the API does not see lab-uneven on brokers 1,2 within 120 s"
		sleep 3
	done
	local act='{"kind":"placement.rebalance"}' plan n body job state
	plan=$(post actions/plan "$act") || fail unbalance "preview refused"
	n=$(echo "$plan" | jq -r '.after.partitions // 0')
	[ "$n" -gt 0 ] || fail unbalance "the preview of the rebalance is empty: $(echo "$plan" | head -c 400)"
	[ "$(echo "$plan" | jq '.blockers | length')" = 0 ] || fail unbalance "the preview is blocked: $(echo "$plan" | jq -c .blockers)"
	echo "  preview: $n partitions to move"
	body=$(echo "$plan" | jq -c --argjson a "$act" '{fingerprint: .fingerprint, confirm: (.confirm // empty)} + $a')
	job=$(post actions/execute "$body" | jq -r '.result.job // empty') || fail unbalance "execution refused"
	[ -n "$job" ] || fail unbalance "no job returned by the execution"
	t0=$SECONDS
	while :; do
		state=$(curl -fsS --max-time 10 "$base/api/v1/clusters/$cluster/moves/$job" 2> /dev/null | jq -r '.job.state' 2> /dev/null || true)
		{ [ "$state" = done ] || [ "$state" = cancelled ]; } && break
		[ $((SECONDS - t0)) -lt 600 ] || fail unbalance "job $job still $state after 600 s"
		sleep 3
	done
	echo "  job $job $state after $((SECONDS - t0)) s"
	[ "$state" = done ] || fail unbalance "job $job ended $state"
	t0=$SECONDS
	until [ "$(uneven_brokers)" = "1,2,3" ]; do
		[ $((SECONDS - t0)) -lt 120 ] || fail unbalance "lab-uneven is on brokers [$(uneven_brokers)], not 1,2,3"
		sleep 3
	done
	lab/scenario.sh unbalance-reset > /dev/null
	echo "OK unbalance"
}

lab/scenario.sh up > /dev/null
lab_up=1
if [ ${#checks[@]} -gt 0 ]; then
	# Nominal state first, in case an earlier run was cut.
	lab/scenario.sh broker-back > /dev/null
	lab/scenario.sh group-recovers > /dev/null
	lab/scenario.sh disk-frees > /dev/null
	lab/scenario.sh unbalance-reset > /dev/null
	if [ -n "$kc_url" ]; then
		base=$kc_url
		echo "koncierge at $base (KC_URL), waiting for the first collection"
	else
		nice -n 15 go build -o "$work/koncierge" ./cmd/koncierge || fail build "go build failed"
		port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
		base=http://127.0.0.1:$port
		mkdir -p "$work/data"
		sed -E "s|^( *listen:).*|\1 127.0.0.1:$port|; s|^( *data_dir:).*|\1 $work/data|" lab/koncierge.yaml > "$work/koncierge.yaml"
		"$work/koncierge" serve -config "$work/koncierge.yaml" > "$work/koncierge.log" 2>&1 &
		pid=$!
		echo "koncierge $pid on $base, waiting for the first collection"
	fi
	t0=$SECONDS
	until curl -fsS --max-time 10 "$base/api/v1/clusters/$cluster/issues" 2> /dev/null | jq -e '.reading != false and (.counts != null)' > /dev/null 2>&1; do
		[ -n "$kc_url" ] || kill -0 "$pid" 2> /dev/null || fail start "koncierge stopped (see the log)"
		[ $((SECONDS - t0)) -lt 120 ] || fail start "no collection within 120 s"
		sleep 2
	done
	echo "first collection after $((SECONDS - t0)) s"
	check_rest
	for c in "${checks[@]}"; do "check_$c"; done
fi
