#!/usr/bin/env bash
# Criteria 2 to 6 and 8 of the v8, on a real ecosystem, in WSL: Koncierge reads a Schema
# Registry (the one of Confluent) and a Kafka Connect worker, and a Kafka broker, of the
# mini-bench banc-consoles/eco:
#   - the messages that kafka-avro-console-producer, kafka-protobuf-console-producer (with a
#     reference) and kafka-json-schema-console-producer write are read in JSON, equal to what
#     was produced, a search finds a field of the decoded text, an identifier the registry does
#     not have and a registry that is stopped give the bytes in hexadecimal with the reason;
#   - the subjects, versions, types, references and levels equal the API of the registry, the
#     difference of two versions names the field added;
#   - a schema compatible and one that is not (Avro, Protobuf, JSON Schema) are told as the
#     registry tells them, nothing is registered, the levels are changed by the action and read
#     back at the registry;
#   - the connectors (a source and a sink of FileStream, with a secret in their settings) equal
#     the API of Connect, the secret is nowhere (answers, notifications, files, log); a task
#     really fails, and is a problem, an event and a notification of the webhook; pause, resume
#     and restart are read back at Connect, a task restarted once its cause is mended runs;
#   - the replay of a range arrives identical (a client of its own, kafka-console-consumer.sh),
#     in order, on the same partition or where the default partitioner of Java puts the key,
#     refused above the ceiling, cancelled; a log with transactions (a commit, an abort, one still
#     open) replays what a consumer of Java in read_committed reads, and a topic kept by
#     compaction (holes, a tombstone for its last message) is counted and copied whole;
#   - the lines of koncierge check for the registry and for Connect.
# The rights of Kafka that the replay takes are tried by recette/pass-security.sh.
#
# Then the writes of the v14 (recette/eco_v14_test.go, TestEcosystemWritesOfTheV14), on the first bench:
#   - the Schema Registry written (schema.register, schema.delete): a version registered (the
#     identifier read back at the registry), an incompatible one refused with the reasons of the registry
#     and nothing registered, the deletion of a version that another schema refers to refused, the
#     two times of a deletion (soft, then permanent, never permanent first) of a version and of a subject
#     read back at the registry (?deleted=true), every write refused in READONLY (the mode of the
#     subject wins over the global one);
#   - Kafka Connect written (connector.create, connector.config, connector.delete): a FileStream source
#     made with a secret in a setting, a configuration with errors told by field as Connect tells them,
#     a configuration changed while the secret is sent back masked (the secret at Connect is the same),
#     a secret entered again, a value masked in part refused, the connector deleted with its name typed;
#     the secrets are in no answer, no file of the data directory (the WAL included), no log;
#   - message.produce encoded by the registry: Avro with the logical types (date, timestamp-millis,
#     decimal, uuid), Protobuf (the second message of its file) and JSON Schema, read back decoded by
#     Koncierge and by the console consumers of the registry, a value refused naming its field, a
#     version "latest" registered since the preview making it stale;
#   - message.produce of several messages (v26, recette/eco_v26_test.go, actions.produce open), on two clusters of Koncierge
#     over the same broker, the second reading the configuration of its topics once an hour: a gesture with keys on a topic of
#     6 partitions, whose preview announces for each message the partition where a consumer of franz-go reads it, at the offset of
#     the answer, with koncierge-produced=act-<number of the entry of the journal> on each and the header typed; then a real
#     partial failure (max.message.bytes of a topic of 3 partitions lowered by a client of the test behind the back of the second
#     cluster, a message of 5,000 bytes in the middle of a gesture): 200 and the warning partial_write, the messages written
#     where the answer says, the refused one (MESSAGE_TOO_LARGE) nowhere in Kafka, the entry of the journal "partial"; the
#     first cluster, which reads the configurations every 2 s, refuses the same gesture at the preview (message_too_large).
#     The approval of a gesture is played by recette/pass-gov.sh.
#
# Then the criteria 5 and 6 of the v14 (recette/eco_v14_lot2_test.go, TestEcosystemStreamsAndCrossReplayOfTheV14), on
# a bench of its own, the two Kafka only (kafka-eco and kafka-eco2, the second from
# banc-consoles/eco/compose-v14.yaml; the test starts them itself and removes them), Koncierge with local accounts:
#   - a Kafka Streams application: WordCountDemo of kafka-streams-examples, run on the libraries of the broker
#     (the Kafka image is Alpine and lacks libstdc++, which RocksDB needs: the JVM is the one of the registry image, in the
#     network of the broker) on a topic that was fed; its group is Stable, protocol type consumer, assignor stream
#     (as the brokers say it), the counts it writes are right, and GET /streams and /streams/streams-wordcount
#     give the application as certain, with at least two sub-topologies chained by a repartition topic, the
#     store of the count (KSTREAM-AGGREGATE-STATE-STORE-0000000003, the demo names none) attached to the one that reads the repartition, and its source (skipped, and said, on an image
#     whose /opt/kafka/libs has no kafka-streams-examples);
#   - the replay of 10,000 messages (null and empty keys and values, binary, headers) from the first cluster to
#     the second (target_cluster): each partition of the target equals the one of the source, in order, with the
#     header koncierge-replay that says the cluster; with the target killed while a replay of 60,000 messages runs (a
#     preview reads the target live: a target that is down is a 502, so it is stopped after the start) the replay
#     pauses after three failures (about 3 minutes: 60 s of produce timeout each), resumes (204) once the target is
#     back and ends the same; a target that submits the family
#     messages to approval while the source does not: 202, the author and an operator of the first cluster only
#     cannot approve, an operator of both does and the replay ends identical.
#
# Then the trials of the v9 (recette/eco_v9_test.go, TestEcosystemTrialsOfTheV9), on a bench of
# its own that adds a second registry and a second worker of Connect to the first one
# (banc-consoles/eco/compose-v9.yaml; the certificates, the file of users and the JAAS file are
# made by the test):
#   - a Schema Registry on https with a basic authentication (the JAAS realm of Jetty): the
#     subjects, versions and identifiers, and the Avro messages that kafka-avro-console-producer
#     writes through it, equal to the registry itself; a wrong password and a CA that is not
#     given are told in words, in the API and in koncierge check, the password is nowhere;
#   - Protobuf messages written by the serializer of Confluent itself (Java, KafkaProtobufSerializer)
#     whose index in their file is not 0 (the second message, a nested one, one nested twice, a map
#     and a repeated field) are decoded to the JSON that was given to the serializer;
#   - Kafka Connect with two workers (same group.id): the work shared, the workers, states and tasks
#     that Koncierge says equal those of the API of Connect, pause, resume, restart and task restart read
#     back at both workers, then the worker that is the first address of Koncierge stops (what it says
#     during the wait of the rebalancing, a task UNASSIGNED under a connector that runs is not RUNNING)
#     and comes back;
#   - the replay of a log whose last message before the last stable offset is cancelled, a transaction
#     that is still open holding the offset back (the case of the step 1 of the v9, proved on kfake
#     until then), equal to what a consumer of Java in read_committed reads.
#
# Then the trials of the v15 (recette/eco_v15_test.go), on a bench of their own (server.properties raises
# message.max.bytes to 16 MiB on the first broker):
#   - S14: an Avro message of the wire format whose bytes are corrupt (a schema identifier that the registry
#     knows), three of them among good ones, written by the producer of the registry: the page reads the good ones
#     decoded and the corrupt ones in hexadecimal with the reason, the filters go on past them;
#   - S15: messages of 5 to 8 MiB and keys of 1 to 6 MiB: read cut at 64 KiB with their size, a light page, the
#     memory of Koncierge bounded, a search finds what is beyond the cut, an Avro message of the wire format
#     whose string is 3 MiB is decoded and cut;
#   - C16.1 (recette/eco_v15_mirror_test.go): MirrorSourceConnector (the jar connect-mirror of the image) made, read
#     and changed by Koncierge with a secret in source.cluster.ssl.key.password and one in
#     source.cluster.sasl.jaas.config, settings that its definition does not type PASSWORD: the five messages are
#     copied, a configuration with errors is told as Connect validates it, the secrets are in no answer, no
#     file of the data directory (the SQLite database and its journal included), no log, no entry of the audit,
#     the trace of a mirror that fails holds none.
#
# Then the readings of the v18 (recette/eco_v18_test.go, TestEcosystemReadingsOfTheV18), on a bench of its own (the
# one of the first test, started again), Koncierge without authentication:
#   - the header: `header=trace` and `header=trace=<start of a value>` give the messages that Kafka holds with such a
#     header (the case ignored), `header=trace=zzz` none, an empty name is a 400; the live tail with the same filter
#     (and with `field`) shows only the messages written meanwhile that carry it;
#   - the field: `field=<path>=<text>` on JSON that the test wrote (nested record, array crossed, number, a text that is
#     not JSON counted in not_json) and on Avro that the registry decodes (nested records, an array of records);
#   - the window: `until` a date between two batches written 3 s apart gives the first batch only, `stopped: until`,
#     `next` the offset of the first message of the second one, in the page and in the export;
#   - the export: 25,000 messages in one partition, three exports in a row give 10,000 (`stopped: cap`, `next` 10000),
#     10,000 and 5,000 (`stopped: end`): offsets 0 to 24999 with no hole and no duplicate, one entry `messages.export`
#     in the audit trail for each, none `messages.read`.
# The masking of the same filters (a field masked, exempted and not) is proved by recette/pass-gov.sh.
#
# Then, in the mode debezium (the first argument: recette/pass-eco.sh debezium [image ...]), the criterion 11 of the v21
# (recette/eco_v21_test.go, TestEcosystemDebeziumOfTheV21), on a bench of its own (banc-consoles/eco/compose-v21.yaml: Kafka,
# a Postgres 18 whose log is logical, a Kafka Connect worker of Debezium; project, containers and ports of their own), Koncierge
# without authentication:
#   - a connector of Debezium for Postgres made through the REST API of Connect with database.password: Koncierge lists it,
#     running with its task, and masks the password (its name, database.password, says it; the plugin types it PASSWORD too and the
#     fields of the plugin equal what Connect validates, but the way by the type alone is not exercised here), the other settings
#     are readable;
#   - rows inserted into Postgres reach the topic (the rows of Postgres and the messages are the same), Koncierge sees the topic
#     and its rate (the rate is that of the day, a 95th percentile: shown, not compared); pause, resume and restart are read back at
#     Connect (a row inserted during the pause waits for the resume; the restart is proved by the connection of Postgres that streams
#     the slot, which must be a new one);
#   - the database stopped: what Connect says of the task with the default settings (errors.max.retries is -1: Debezium retries
#     without end and the task stays RUNNING), then, with errors.max.retries=0 and once the task has restarted with it (a new
#     connection to Postgres, a row inserted after the change in the topic), a task FAILED whose trace names an error of the
#     connection to the database (PSQLException, Connection refused, terminating connection, connection attempt failed, Broken
#     pipe or I/O error; the one seen is in the findings), which Koncierge says (state, trace, problem), and the task restarted by
#     Koncierge once the database is back;
#   - the password is in no answer, no entry of the audit trail, no file of the data directory, no line of the log.
# It needs the image of Kafka, quay.io/debezium/connect:3.3 (KC_DEBEZIUM_IMAGE) and pgvector/pgvector:0.8.7-pg18-trixie
# (KC_POSTGRES_IMAGE), not the registry. About 4 minutes an image.
#
# With KC_REGISTRY=karapace (C15.2) the registry that Koncierge reads and writes is Karapace 6.2.4
# (ghcr.io/aiven-open/karapace, banc-consoles/eco/compose-v15.yaml, http://127.0.0.1:28584, its topic of schemas
# of its own) instead of the one of Confluent, whose console tools still write and read the messages. Only the two
# tests that go through the registry are played (TestEcosystemOnARealKafka and TestEcosystemWritesOfTheV14):
# the others have a registry of their own (https and basic authentication of Jetty, a replay, Streams).
#
#   recette/pass-eco.sh [debezium] [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#
# Needs docker and Go, and the images already here (never pulled): the image of Kafka, which
# is also that of Connect, and confluentinc/cp-schema-registry:7.9.1. Each image is a pass of
# a few minutes (about 3 for each of the first three tests, about 8 for the last), one after the other; the
# bench is three JVMs of 256 MB at most, five for the trials, and the tests
# run at nice 15 (the workstation is limited by its CPU). The tests build their own copy of the
# binary of Koncierge in a temporary directory (TestMain), so neither bin/koncierge nor make
# build is needed, and a server running on bin/koncierge is left alone. Environment:
# KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-eco: one log per image stays
# there). The lines "fact:" of the test, the findings of the run, are printed after each pass.
# The pass takes the lock of the bench eco (/tmp/kc-banc-eco.lock) and one of the two places of bench of the machine
# (/tmp/kc-banc-slot-1.lock or -2), and waits for them: the other passes of the bench eco and the other places wait too.
# Whatever happens, the bench is removed at the end. Exit status 0 when every test passed on
# every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-eco}
mode=all
if [ "${1:-}" = debezium ]; then
	mode=debezium
	shift
	work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-eco-debezium}
fi
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
registry=${KC_REGISTRY_IMAGE:-confluentinc/cp-schema-registry:7.9.1}
tests='^(TestEcosystemOnARealKafka|TestEcosystemTrialsOfTheV9|TestEcosystemWritesOfTheV14|TestEcosystemStreamsAndCrossReplayOfTheV14|TestEcosystemHostileMessagesOfTheV15|TestEcosystemMirrorSourceOfTheV15|TestEcosystemReadingsOfTheV18)$'
needs=("$registry")
if [ "$mode" = debezium ]; then
	tests='^TestEcosystemDebeziumOfTheV21$'
	needs=("${KC_DEBEZIUM_IMAGE:-quay.io/debezium/connect:3.3}" "${KC_POSTGRES_IMAGE:-pgvector/pgvector:0.8.7-pg18-trixie}")
elif [ "${KC_REGISTRY:-}" = karapace ]; then
	tests='^(TestEcosystemOnARealKafka|TestEcosystemWritesOfTheV14)$'
	needs+=("${KC_KARAPACE_IMAGE:-ghcr.io/aiven-open/karapace:6.2.4}")
	work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-eco-karapace}
fi
# KC_ECO_ONLY: a regular expression of the tests to play instead of the list above (to try one test alone).
tests=${KC_ECO_ONLY:-$tests}
mkdir -p "$work"

# The bench, then a place among the two; the other passes of the bench eco wait here, so that the cleanup below removes
# nobody else's containers.
exec 9> /tmp/kc-banc-eco.lock
if ! flock -n 9; then echo "waiting for the bench eco..."; flock 9; fi
slot=
while [ -z "$slot" ]; do
	for n in 1 2; do
		exec 8> "/tmp/kc-banc-slot-$n.lock"
		if flock -n 8; then slot=$n; break; fi
		exec 8>&-
	done
	[ -n "$slot" ] || { echo "waiting for a place on the machine..."; sleep 10; }
done
echo "bench eco and place $slot taken"

bench_down_eco() { KC_V9_DIR=/tmp docker compose -f banc-consoles/eco/compose.yaml -f banc-consoles/eco/compose-v9.yaml -f banc-consoles/eco/compose-v14.yaml -f banc-consoles/eco/compose-v15.yaml down -v --remove-orphans > /dev/null 2>&1 || true; }
bench_down_v21() { KC_V21_DB_PASSWORD=- docker compose -f banc-consoles/eco/compose-v21.yaml down -v --remove-orphans > /dev/null 2>&1 || true; }
bench_down() { if [ "$mode" = debezium ]; then bench_down_v21; else bench_down_eco; fi; }
trap bench_down EXIT

rows=()
fails=0
for image in "${images[@]}"; do
	missing=""
	for need in "$image" "${needs[@]}"; do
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
	KC_KAFKA_IMAGE=$image KC_REGISTRY_IMAGE=$registry nice -n 15 go test -tags bench -count=1 -timeout 30m -v \
		-run "$tests" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^(--- |=== RUN|ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E '^ +eco(_review|_v9|_v14|_v14_lot2|_v15|_v15_mirror|_v18|_v21|_v26)?_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +eco(_review|_v9|_v14|_v14_lot2|_v15|_v15_mirror|_v18|_v21|_v26)?_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 30 || true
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
