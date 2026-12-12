#!/usr/bin/env bash
# Step D8a of the v17 (criteria 9 and 10 of the frame), the alert model on real brokers: the alerts on the events of the
# journal (alerts.events), the ACLs that Koncierge follows, and the rule that compares with the hour before. The bench is the
# mini-bench of the security (banc-consoles/secure: one broker whose authorizer is active, a SCRAM account kc for Koncierge that
# is no super user), the tests are in recette/alertmodel_test.go, with a webhook in the process of the test that dates what it
# receives. The Kafka tools of the container (kafka-topics.sh, kafka-configs.sh, kafka-acls.sh) make the events.
#
#   TestAlertModelEvents (every version, about 15 minutes): a topic created and deleted, the configuration of a topic changed,
#     an ACL added and removed, each by a tool of Kafka: one notification each at the webhook (phase event, one line, "hors de
#     Koncierge" for the ACLs) and the delay, from the command, of the cycle of reading and the window of 60 s; an ACL made by
#     the action of Koncierge (recipe of a producer): by koncierge, with the identifier of its audit, "par Koncierge"; 400
#     topics created by one call: one notification that says 400 and names three; Koncierge killed and started again: no
#     notification is sent again, and an event that follows is told once.
#   TestAlertModelRelativeRule (ONE version, about 115 minutes): a producer at a steady 30 messages a second for 70 minutes,
#     the rule "topic.produced vs 1h, < -50 %, for 10m" raises nothing meanwhile; the producer is stopped: the problem
#     rule_crossed (value, reference, variation) and the notification; the producer starts again: the problem and the
#     notification of the end. The rule does not depend on the version of Kafka (it reads the series that Koncierge made of
#     the offsets), so it is played on RELATIVE_ON (default apache/kafka:4.4.0) only; it fails after 130 minutes.
#
#   recette/pass-alertmodel.sh [version ...]   default: 3.9.2 4.4.0 (a bare version, 3.9.2, stands for apache/kafka:3.9.2;
#                                              an argument with a colon is a whole image)
#   RELATIVE_ON=apache/kafka:3.9.2 recette/pass-alertmodel.sh ...   plays the rule on another image than 4.4.0 (none: RELATIVE_ON=-)
#
# Needs docker, openssl and Go, and the images already here (never pulled). The script holds the lock of the bench
# (/tmp/kc-banc-secure.lock, shared with the other passes of banc-consoles/secure) for the whole run, the long case included,
# and one place of two for a bench on the machine (/tmp/kc-banc-slot-1.lock or -2, the one that is free, else it waits): do
# not wrap it in flock. The tests run at nice 15; they build their own copy of the binary of Koncierge (TestMain).
# KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-alertmodel: one log per image stays there). The lines
# "fact:" of the tests, with the delays measured, are printed after each pass. Whatever happens, the bench is removed at the
# end (docker compose down -v). Exit status 0 when every case passed on every version.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-alertmodel}
relative_on=${RELATIVE_ON:-apache/kafka:4.4.0}
images=()
for v in "$@"; do
	case "$v" in
		*:*) images+=("$v") ;;
		*) images+=("apache/kafka:$v") ;;
	esac
done
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
mkdir -p "$work"

command -v docker > /dev/null || {
	echo "docker is required"
	exit 2
}
exec 9> /tmp/kc-banc-secure.lock
flock 9
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() { docker compose -f banc-consoles/secure/compose.yaml down -v --remove-orphans > /dev/null 2>&1 || true; }
trap bench_down EXIT

rows=()
fails=0
for image in "${images[@]}"; do
	if ! docker image inspect "$image" > /dev/null 2>&1; then
		echo "$image is not here, and images are never pulled"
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
	relative=""
	timeout=40m
	if [ "$image" = "$relative_on" ]; then
		relative=1
		timeout=170m
		echo "(and the rule against the hour before: about two hours)"
	fi
	KC_ALERTMODEL_RELATIVE=$relative KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout "$timeout" -v \
		-run '^(TestAlertModelEvents|TestAlertModelRelativeRule)$' ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" || true
	echo "findings:"
	grep -E '^ +alertmodel_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +alertmodel_test.go:[0-9]+: fact: /  - /' || true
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
