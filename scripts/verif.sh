#!/usr/bin/env bash
# The single verification command (`make verif`): every check of the repository, one after the other, one
# verdict at the end. Each phase writes its output to bin/verif/<phase>.log; a red phase does not stop the next
# ones (the whole verdict at once), except the build, which Playwright needs. The phases never overlap, so that
# the time thresholds of the tests are judged on a machine that runs nothing else. The Makefile runs this script
# under `nice -n 15` and exports KONCIERGE_TEST_SLOW (1, or the factor of the machine from local.mk).
#
# Two variables narrow a run, for trying the script itself (a full run is more than 90 minutes):
#   VERIF_PHASES  the phases to run, among: fmt vet test race check build e2e measure (default: all, in this order; the
#                 run goes in the order of the script, and an unknown name is an error, said before anything runs)
#   VERIF_GOPKGS  the Go packages of the `test` and `race` phases (default: ./...)
# The last phase, `measure`, plays the e2e tests tagged @measure on a new server, alone, and shows their times (value, limit,
# reference, median of the last 5, OVER): "MEASURED (n over)". A time over its limit is not red and changes nothing of the
# exit; an error other than that (the run fell, wrote nothing) is said in the verdict. History: bin/measures.tsv, not emptied.
# When either narrows the run, the line of verdict says so ("verdict: GREEN (partial: ...)"): a partial green is
# not the green of `make verif`.
set -u
cd "$(dirname "$0")/.."
root=$PWD

phases=${VERIF_PHASES:-fmt vet test race check build e2e measure}
pkgs=${VERIF_GOPKGS:-./...}
for p in $phases; do
	case " fmt vet test race check build e2e measure " in *" $p "*) ;; *)
		echo "verif: unknown phase \"$p\" in VERIF_PHASES (phases: fmt vet test race check build e2e measure)" >&2
		exit 2
		;;
	esac
done
# The phases say themselves what is short: a -short of the environment would skip 45 tests of the phase test without a word.
case " ${GOFLAGS:-} " in *" -short "* | *" -short="* | *" --short"*)
	echo "verif: GOFLAGS holds -short, which skips tests without a word: take it out" >&2
	exit 2
	;;
esac
partial=""
[ -z "${VERIF_PHASES:-}" ] || partial="phases $phases"
[ -z "${VERIF_GOPKGS:-}" ] || partial="${partial:+$partial, }packages $pkgs"
logs=bin/verif
rm -rf "$logs" && mkdir -p "$logs"

names=() times=() verdicts=()
failed=0
build_red=0

# phase NAME COMMAND...: runs the phase if it was asked for, journals it, records its duration and verdict.
# A phase that sets $note (a function of the log, run after the command) adds a remark to a green verdict.
phase() {
	local name=$1 start rc verdict
	shift
	[[ " $phases " == *" $name "* ]] || return 0
	names+=("$name")
	if { [ "$name" = e2e ] || [ "$name" = measure ]; } && [ "$build_red" = 1 ]; then
		times+=("-")
		verdicts+=("SKIPPED (the build is red)")
		failed=1
		return 0
	fi
	echo "== $name: $*"
	start=$SECONDS
	"$@" >"$logs/$name.log" 2>&1
	rc=$?
	times+=("$(printf '%dm%02ds' $(((SECONDS - start) / 60)) $(((SECONDS - start) % 60)))")
	if [ "$rc" = 0 ]; then
		verdict=PASS
		if [ "$name" = build ]; then
			local drift
			drift=$(git status --porcelain -- web/dist | wc -l)
			[ "$drift" = 0 ] || verdict="PASS (web/dist differs from the commit: $drift files)"
		fi
	else
		verdict="FAIL (exit $rc)"
		failed=1
		[ "$name" = build ] && build_red=1
	fi
	verdicts+=("$verdict")
}

gotest() { go test -count=1 -timeout 120m "$@"; }
gorace() { # PACKAGES: with everything asked, the 2100 tests of internal/clusters, in series in one process, are dealt to four processes
	# The checks of pointers that -race adds are left out of the SQLite translated from C (unsafe all over), a third of the time.
	local args=(-race -short '-gcflags=modernc.org/...=-d=checkptr=0') pkg=koncierge/internal/clusters rc=0 pids=() tests others i parts
	if [ "$*" != ./... ]; then gotest "${args[@]}" "$@"; return; fi
	others=$(go list ./... | grep -vx $pkg)
	tests=$(go test "${args[@]}" -list '^Test' $pkg) || { echo "$tests"; tests=; rc=1; }
	tests=$(grep '^Test' <<<"$tests")
	if [ -z "$tests" ] || [ -z "$others" ]; then
		echo "race: the tests of $pkg or the packages were not listed"
		rc=1
	fi
	parts=$(mktemp -d)
	[ -z "$tests" ] || for i in 0 1 2 3; do
		gotest "${args[@]}" -run "^($(awk -v i=$i 'NR % 4 == i' <<<"$tests" | paste -sd'|'))\$" $pkg >"$parts/$i" 2>&1 &
		pids+=($!)
	done
	[ -z "$others" ] || gotest "${args[@]}" $others || rc=1
	for i in "${!pids[@]}"; do
		wait "${pids[$i]}" || rc=1
		cat "$parts/$i"
	done
	rm -r "$parts"
	return $rc
}
check_web() { (cd web && npm run check); }
build_all() { (cd web && npm run build) && make --no-print-directory build; }
# The e2e phase. KONCIERGE_E2E_LOTS=N (default 1): with 1, the mode of before: the specs that suppose a young server first, on a
# server of their own (web/e2e/young-server.txt), then the rest, in series. With N > 1, N servers at the same time, one lot of specs
# each (scripts/lots.mjs: slots of scripts/e2e-slots.tsv, lot = slot modulo N), and one more server for the young specs, all at once:
# a server, a JSON report, a log (bin/verif/e2e-lot-K.log) and one worker by lot, ports from VERIF_E2E_PORT0 (20000) + 150 k. A taken
# port is a refusal, said before anything runs. The composition of each lot is written to e2e.log; the reports expected, one by line,
# to bin/verif/e2e-runs.txt (scripts/rejeu.mjs reads them, and a report that is missing there is a red case).
# VERIF_E2E_SPECS (trial of the script): the spec files, separated by spaces, to which the phase is narrowed.
port_taken() { # BASE: the first of the five ports of a server of the suite that something listens on, or nothing
	local b=$1 p
	for p in $b $((b + 51)) $((b + 52)) $((b + 53)) $((b + 102)); do
		if ss -ltnH "sport = :$p" 2>/dev/null | grep -q .; then echo "$p"; return 0; fi
	done
	return 1
}
e2e() {
	local lots=${KONCIERGE_E2E_LOTS:-1} port0=${VERIF_E2E_PORT0:-20000} rc=0 i p only=() young=() runs=() pids=() names=()
	case $lots in '' | *[!0-9]* | 0) echo "e2e: KONCIERGE_E2E_LOTS must be an integer, 1 or more (got \"$lots\")"; return 1 ;; esac
	[ -z "${VERIF_E2E_SPECS:-}" ] || only=(--only "${VERIF_E2E_SPECS// /,}")
	mapfile -t young < <(node scripts/lots.mjs --n 1 --young "${only[@]}")
	: >"$logs/e2e-runs.txt"
	if [ "$lots" = 1 ]; then
		# One JSON report by run (PLAYWRIGHT_JSON_OUTPUT_NAME): the sorted replay below reads them (scripts/rejeu.mjs).
		local rest=() ys=()
		if [ -n "${VERIF_E2E_SPECS:-}" ]; then
			mapfile -t rest < <(node scripts/lots.mjs --n 1 --lot 1 "${only[@]}" | sed '/^$/d; s|^|e2e/|')
			ys=("${young[@]/#/e2e/}")
		fi
		if [ ${#young[@]} -gt 0 ] && [ -n "${young[0]}" ]; then
			echo "bin/verif/e2e-young.json" >>"$logs/e2e-runs.txt"
			(cd web && PLAYWRIGHT_JSON_OUTPUT_NAME="$root/$logs/e2e-young.json" KONCIERGE_E2E_YOUNG=only npx playwright test "${ys[@]}") || rc=1
		fi
		# Narrowed to specs that are all young: nothing is left, and playwright without a file would play the whole suite.
		if [ -n "${VERIF_E2E_SPECS:-}" ] && [ ${#rest[@]} -eq 0 ]; then return $rc; fi
		echo "bin/verif/e2e-rest.json" >>"$logs/e2e-runs.txt"
		(cd web && PLAYWRIGHT_JSON_OUTPUT_NAME="$root/$logs/e2e-rest.json" KONCIERGE_E2E_YOUNG=skip npx playwright test "${rest[@]}") || rc=1
		return $rc
	fi
	# N lots, and the young specs on one more server (nothing to play for them: no server)
	local n=$lots
	[ -n "${young[0]:-}" ] && n=$((lots + 1))
	for ((i = 0; i < n; i++)); do
		if p=$(port_taken $((port0 + 150 * i))); then
			echo "e2e: REFUSED, port $p is taken (server $((i + 1)) of $n, base $((port0 + 150 * i))); nothing was started"
			return 1
		fi
	done
	echo "e2e: $lots lots$([ "$n" -gt "$lots" ] && echo " and a server for the young specs"), ports from $port0 by steps of 150"
	node scripts/lots.mjs --n "$lots" "${only[@]}"
	for ((i = 1; i <= n; i++)); do
		local name files=() env=()
		if [ "$i" -le "$lots" ]; then
			name=lot-$i
			mapfile -t files < <(node scripts/lots.mjs --n "$lots" --lot "$i" "${only[@]}" | sed '/^$/d; s|^|e2e/|')
			env=(-u KONCIERGE_E2E_YOUNG)
			[ -n "${files[0]:-}" ] || { echo "e2e: $name has no spec, not started"; continue; }
		else
			name=young
			files=("${young[@]/#/e2e/}")
			env=(KONCIERGE_E2E_YOUNG=only)
		fi
		echo "bin/verif/e2e-$name.json" >>"$logs/e2e-runs.txt"
		(cd web && env "${env[@]}" KONCIERGE_E2E_PORT_BASE=$((port0 + 150 * (i - 1))) PLAYWRIGHT_JSON_OUTPUT_NAME="$root/$logs/e2e-$name.json" \
			npx playwright test "${files[@]}" --workers=1 >"$root/$logs/e2e-$name.log" 2>&1) &
		pids+=($!)
		names+=("$name")
	done
	for i in "${!pids[@]}"; do
		wait "${pids[$i]}" || rc=1
		echo "== ${names[$i]} ($([ -f "$logs/e2e-${names[$i]}.json" ] && echo report written || echo NO REPORT)): $logs/e2e-${names[$i]}.log"
		grep -E '✘|^\s+[0-9]+ (failed|flaky|passed|skipped|did not run)' "$logs/e2e-${names[$i]}.log" | head -30
	done
	return $rc
}
# The measures, on a server of their own: a red here is a blocking check of a measuring spec that fell, not a time over.
# The table comes from scripts/measures.mjs; this function always ends 0, and its verdict is read from the log below.
measure() {
	local run="$root/$logs/measure-run.tsv" rc=0
	: >"$run"
	(cd web && KONCIERGE_E2E_MEASURE=only KONCIERGE_MEASURE=1 KONCIERGE_MEASURES="$run" npx playwright test) || rc=$?
	node scripts/measures.mjs "$run" "$root/bin/measures.tsv"
	[ "$rc" = 0 ] || echo "MEASURE ERROR: the run of the measuring specs ended with exit $rc (see above)"
	return 0
}

echo "verification of $(git describe --tags --always --dirty 2>/dev/null || echo dev), KONCIERGE_TEST_SLOW=${KONCIERGE_TEST_SLOW:-1}, logs in $logs/"
phase fmt make --no-print-directory fmt
phase vet make --no-print-directory vet
phase test gotest $pkgs
phase race gorace $pkgs
phase check check_web
phase build build_all
phase e2e e2e
phase measure measure

# The verdict of the measures is the lines of its log that say it (MEASURED (n over), and MEASURE ERROR: ... when the run fell, wrote
# nothing or a blocking check went red: both are said), and never fails the run.
for i in "${!names[@]}"; do
	[ "${names[$i]}" = measure ] || continue
	case ${verdicts[$i]} in SKIPPED*) ;; *) verdicts[$i]=$(grep -E '^(MEASURED|MEASURE ERROR)' "$logs/measure.log" | paste -sd';' - | sed 's/;/; /g' | grep . || echo "MEASURE ERROR: no verdict in $logs/measure.log") ;; esac
done

# The sorted replay: each red case of the phases test, race and e2e is replayed alone (scripts/rejeu.mjs). A phase whose red
# cases all turn green is "UNSTABLE" (not red); the others stay red. fmt, vet, check and build are not replayed: red is red.
replayed=()
for i in "${!names[@]}"; do
	case ${names[$i]}:${verdicts[$i]} in test:FAIL* | race:FAIL* | e2e:FAIL*) replayed+=("${names[$i]}") ;; esac
done
if [ ${#replayed[@]} -gt 0 ]; then
	echo "== replay of the red cases (${replayed[*]}), at most 30 minutes"
	node scripts/rejeu.mjs "${replayed[@]}" >"$logs/rejeu.log" 2>&1
	for i in "${!names[@]}"; do
		res=$(grep -P "^RESULT\t${names[$i]}\tunstable\t" "$logs/rejeu.log")
		[ -z "$res" ] || verdicts[$i]="UNSTABLE (${res##*$'\t'} unstable, listed: bin/verif/rejeu.log)"
	done
fi
failed=0
for v in "${verdicts[@]}"; do case $v in FAIL* | SKIPPED*) failed=1 ;; esac; done
unstable=$([ -f "$logs/rejeu.tsv" ] && grep -c -P '\tunstable\t' "$logs/rejeu.tsv")

echo
printf '%-8s %-8s %s\n' phase duration verdict
for i in "${!names[@]}"; do
	printf '%-8s %-8s %s\n' "${names[$i]}" "${times[$i]}" "${verdicts[$i]}"
done
if [ "$failed" = 0 ]; then
	echo "verdict: GREEN$([ "${unstable:-0}" = 0 ] || echo " ($unstable unstable, listed)")${partial:+ (partial: $partial)}"
else
	echo "verdict: RED${partial:+ (partial: $partial)}"
	for i in "${!names[@]}"; do
		case ${verdicts[$i]} in FAIL*)
			echo "--- ${names[$i]} (bin/verif/${names[$i]}.log), what failed:"
			grep -E '^(--- FAIL|FAIL|panic:|WARNING: DATA RACE|gofmt needed|\s*✘|\s+[0-9]+ (failed|flaky))' "$logs/${names[$i]}.log" | head -20 | grep . || tail -5 "$logs/${names[$i]}.log"
			;;
		esac
	done
fi
[ "${unstable:-0}" = 0 ] || { echo "unstable cases (replayed green):"; grep -P '\tunstable\t' "$logs/rejeu.tsv" | cut -f1,3 | sed 's/^/  /'; }
exit "$failed"
