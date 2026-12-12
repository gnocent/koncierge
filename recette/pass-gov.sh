#!/usr/bin/env bash
# Criteria 2 and 3 of the v13 (approvals and masking), on a real Kafka and a real
# OpenLDAP: Koncierge runs for real, behind the directory of the bench, on the
# mini-bench banc-consoles/secure (one broker with SASL and TLS, where a SCRAM
# account can sign in), and is driven through its HTTP API by three operators of
# the directory (auteur, approbateur, exempte; the last is in the group that
# masking.exempt.groups names). The cluster has actions.approval: [destructive,
# security]. Proved:
#   - topic.delete by auteur answers 202 and the topic is still on Kafka
#     (kafka-topics.sh); auteur approving his own request is a 403; approbateur
#     approves with the fingerprint and the name of the preview of now (200) and the
#     topic is gone from Kafka; the audit holds action.topic.delete by approbateur
#     with requested_by auteur, and the requests by auteur;
#   - scram.upsert without a password answers 202 with generated_password; before the
#     approval the account does not sign in (a client of Kafka, kafka-configs.sh lists no
#     credential); after the approval by approbateur it does; the password is in
#     no file of the data directory of Koncierge (the bytes, WAL included), in no
#     log, no entry of the audit, and in no answer of the API but the one that gives it;
#   - value.customer.email (method email) on a JSON topic, an Avro topic and a
#     Protobuf topic, written by a real producer (the two last in the wire format of
#     the registry): auteur and approbateur, who are operators, read j•••@example.com,
#     exempte (group of the directory) reads it in the clear, a filter on the
#     e-mail in the clear finds 0 messages for the masked and 1 for the exempted, and
#     the audit of the readings says masked or in the clear;
#   - topic.config (the family topics, not listed) runs at once (200), read back on Kafka.
# Then the criterion 3 of the v18 (recette/gov_v18_test.go), on the same messages: the filter field=customer.email=<text>
# judges what the caller reads. For auteur and approbateur the clear address finds 0 messages and the masked one
# finds the message, for exempte the other way round; customer.name, which no rule masks, is found by both; the same
# in an export (the audit holds one entry messages.export for each, masked as the caller was) and in the live tail.
# Then the approval of a gesture of messages (v26, recette/gov_v26_test.go): the cluster opens actions.produce and submits the
# family messages to approval; auteur asks for 3 messages with keys (an e-mail in each value, a token in a header x-token, topic
# gov-batch of 3 partitions, a rule on the e-mail and on the header): 202, nothing in Kafka; the preview of now gives the content,
# which auteur reads as he typed it, approbateur reads with the e-mail and the token masked (what his masking hides is in no byte
# of the answer), exempte reads in the clear; approbateur approves: the messages are in Kafka as typed, at the partitions the
# preview announced, each with koncierge-produced=act-<number of the entry of the journal>; once decided, nobody reads any content;
# no e-mail and no token is in the journal, the files of the data directory (WAL included) or the log.
# The Schema Registry is the one in memory of internal/registry/fake behind a local
# HTTP server, not the one of Confluent: its image is not always here, and Koncierge
# against the real registry is the job of recette/pass-eco.sh.
#
#   recette/pass-gov.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#   recette/pass-gov.sh tls [image ...]  only the directory over TLS (T9.3 of the v21, TestGovernanceLDAPTLS):
#                                        the same OpenLDAP with a certificate that an authority of the bench
#                                        signed (openssl, made by the test), a login over ldaps:// and over
#                                        ldap:// with StartTLS, and the refusal of an authority that Koncierge
#                                        does not know, with what the person reads and what the server logs.
#                                        The image of the directory is not rebuilt: the certificates and
#                                        banc-consoles/ldap/slapd.tls.conf are mounted, and the container
#                                        (kc-ldap-gov-tls, on two free local ports) adds ldaps:/// to its listeners.
#
# Needs docker, openssl and Go, and the images already here (never pulled): the image of
# Kafka and koncierge-banc-ldap (built from banc-consoles/ldap). Each image is a pass of
# about 3 minutes, one after the other; the bench is one broker of 256 MB of heap and a
# small OpenLDAP (the container kc-ldap-gov, on 127.0.0.1:1390: the OpenLDAP of the main
# bench, kc-ldap on 1389, is left alone), and the tests run at nice 15 (the workstation
# is limited by its CPU; do not play it with the 12 brokers of the main bench running).
# The tests build their own copy of the binary of Koncierge in a temporary directory
# (TestMain), so neither bin/koncierge nor make build is needed. Environment:
# KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-gov: one log per
# image stays there). The lines "fact:" of the test, the findings of the run, are printed
# after each pass. Whatever happens, the bench and the directory are removed at the end.
# The script holds the lock of the mini-bench (/tmp/kc-banc-secure.lock, shared with the other passes of
# banc-consoles/secure) and one place of two for a bench on the machine (/tmp/kc-banc-slot-1.lock or -2, the one
# that is free, else it waits): do not wrap it in flock.
# Exit status 0 when every test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-gov}
test_name='^TestGovernanceOnARealKafka$'
suffix=""
if [ "${1:-}" = tls ]; then
	shift
	suffix=-tls
	test_name='^TestGovernanceLDAPTLS$'
fi
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
ldap_image=koncierge-banc-ldap
mkdir -p "$work"

exec 9> /tmp/kc-banc-secure.lock
flock 9
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() {
	docker compose -f banc-consoles/secure/compose.yaml down -v > /dev/null 2>&1 || true
	docker rm -f -v kc-ldap-gov kc-ldap-gov-tls > /dev/null 2>&1 || true
}
trap bench_down EXIT

if docker ps --format '{{.Names}}' | grep -qE '^kafka-[abc]-[1-4]$'; then
	echo "note: the main bench is running; the pass is slower, and it is not touched"
fi

rows=()
fails=0
for image in "${images[@]}"; do
	missing=""
	for need in "$image" "$ldap_image"; do
		if ! docker image inspect "$need" > /dev/null 2>&1; then missing=$need; fi
	done
	if [ -n "$missing" ]; then
		echo "$missing is not here, and images are never pulled"
		rows+=("$image|MISSING")
		fails=$((fails + 1))
		continue
	fi
	log="$work/$(tr '/:' '--' <<< "$image")$suffix.log"
	echo
	echo "=== $image ==="
	bench_down
	start=$SECONDS
	status=0
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 30m -v \
		-run "$test_name" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^(--- |=== RUN|ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E "^ +gov(_v18|_v26|_tls)?_test.go:[0-9]+: fact: " "$log" | sed -E "s/^ +gov(_v18|_v26|_tls)?_test.go:[0-9]+: fact: /  - /" || true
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
