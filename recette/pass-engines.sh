#!/usr/bin/env bash
# T4.12 of the v21, on a real Kafka: what Koncierge says of a real job of Flink and of a real job of Spark that
# read a topic. Neither engine joins a consumer group (each assigns its partitions itself), so Kafka sees an
# Empty group with no member, if the engine commits at all. The bench is banc-consoles/engines (one broker,
# Flink 1.20 with a job manager and a task manager, Spark 4.0.1 on one JVM; the topic is written to all the time).
# The oracle is kafka-consumer-groups.sh in the container of the broker, asked without Koncierge:
#   - TestFlinkOnARealKafka: a SQL job (Kafka source with a fixed group, checkpoints every 30 s) commits at
#     each checkpoint: Kafka lists the group, Empty, no member, the offsets advance; Koncierge says it manual
#     and active, with the lag of Kafka (on a cluster with the stream of __consumer_offsets and on one read by
#     the captures alone). The job is cancelled: the group stays and its offsets stand still; 5 minutes after
#     its last commit (the floor of the window of a manual group) Koncierge says it inactive and told stopped
#     with lag. A second job without checkpoint reads (its sink prints) and commits nothing with the default settings
#     of the connector (its auto-commit option is not tried): Kafka has no such group, and Koncierge is asked what it
#     shows (fact).
#   - TestSparkOnARealKafka: a Structured Streaming query with kafka.group.id fixed reads and commits nothing
#     to Kafka (it keeps its offsets in its checkpoint, which must advance while the query runs): Kafka has no such group,
#     and Koncierge shows none (fact). This is the limit T4.12: Koncierge raises no_reader on a topic that a live query of
#     Spark reads, since Spark has no group in Kafka (a "fact: limit T4.12" line says it); the option
#     kafka.enable.auto.commit is refused by Spark.
#
#   recette/pass-engines.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker and Go, and the images already here (never pulled): the Kafka image, flink:1.20-java17
# (KC_FLINK_IMAGE) and apache/spark:4.0.1 (KC_SPARK_IMAGE). The jars of the Kafka connector are not in the
# images: banc-consoles/engines/jars.sh downloads them once; the pass only checks them and names the one that is
# missing. About 15 minutes per image (the window of 5 minutes is in it), one after the other; the bench is a
# broker of 256 MB, a job manager of 1 GB, a task manager of 1.25 GB and a Spark of 1.25 GB, and the tests run
# at nice 15. The script waits for /tmp/kc-banc-engines.lock, then for one of the two places of the machine
# (/tmp/kc-banc-slot-1.lock, -2). Environment: KONCIERGE_PASS_DIR is the working directory
# (/tmp/koncierge-pass-engines: one log per image stays there); KONCIERGE_PASS_RUN is the
# regular expression of the tests to play (both by default: TestFlinkOnARealKafka, TestSparkOnARealKafka). The lines "fact:" of the tests are printed
# after each pass. Whatever happens, the bench is removed at the end. Exit status 0 when every test passed on
# every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-engines}
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
# Bare versions are the images of Kafka here: 3.9.2 is apache/kafka:3.9.2.
for i in "${!images[@]}"; do
	case "${images[$i]}" in */*) ;; *) images[$i]="apache/kafka:${images[$i]}" ;; esac
done
flink=${KC_FLINK_IMAGE:-flink:1.20-java17}
spark=${KC_SPARK_IMAGE:-apache/spark:4.0.1}
export KC_FLINK_IMAGE=$flink KC_SPARK_IMAGE=$spark
mkdir -p "$work"

# The jars first: nothing is taken, and nothing is downloaded here.
if ! bash banc-consoles/engines/jars.sh --check; then
	echo "the jars of the Kafka connector are missing: run banc-consoles/engines/jars.sh"
	exit 1
fi

# The bench, then a place among the two; the other passes of the bench engines wait here, so that
# the cleanup below removes nobody else's containers.
exec 9> /tmp/kc-banc-engines.lock
if ! flock -n 9; then echo "waiting for the bench engines..."; flock 9; fi
slot=
while [ -z "$slot" ]; do
	for n in 1 2; do
		exec 8> "/tmp/kc-banc-slot-$n.lock"
		if flock -n 8; then slot=$n; break; fi
		exec 8>&-
	done
	[ -n "$slot" ] || { echo "waiting for a place on the machine..."; sleep 10; }
done
echo "bench engines and place $slot taken"

bench_down() {
	docker compose -f banc-consoles/engines/compose.yaml --profile '*' down -v --remove-orphans > /dev/null 2>&1 || true
}
trap bench_down EXIT

rows=()
fails=0
for image in "${images[@]}"; do
	missing=""
	for need in "$image" "$flink" "$spark"; do
		if ! docker image inspect "$need" > /dev/null 2>&1; then missing=$need; fi
	done
	if [ -n "$missing" ]; then
		echo "$missing is not here, and images are never pulled"
		rows+=("$image|MISSING")
		fails=$((fails + 1))
		continue
	fi
	log="$work/$(tr '/:' '--' <<< "$image").log"
	echo
	echo "=== $image ==="
	bench_down
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 40m -v \
		-run "${KONCIERGE_PASS_RUN:-^Test(Flink|Spark)OnARealKafka\$}" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E '^ +[a-z_0-9]+_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +[a-z_0-9]+_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z_0-9]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 30 || true
		rows+=("$image|FAIL ($((SECONDS - start)) s)")
		fails=$((fails + 1))
	else
		rows+=("$image|PASS ($((SECONDS - start)) s)")
	fi
done

echo
echo "=== result ==="
for row in "${rows[@]}"; do printf '%-24s %s\n' "${row%%|*}" "${row#*|}"; done
exit $((fails > 0 ? 1 : 0))
