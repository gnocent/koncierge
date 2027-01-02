#!/usr/bin/env bash
# Criteria 3 to 7 and 10 of the v7, on a real Kafka, in WSL: Koncierge signs in
# to the mini-bench (bench/secure: one broker with SASL, TLS and ACLs)
# as kc, a SCRAM-SHA-512 account that is no super user, and the security of
# Kafka is read and changed through its API:
#   - the rights that Koncierge computes from the ACLs (literal, prefixed,
#     wildcard, denying, and those of everyone) are what Kafka does, asked of
#     clients of the principals;
#   - the recipe of a producer, its preview, its effect on a real producer,
#     its removal, the protection of the account of Koncierge, the 403 of a
#     cluster that did not open actions.security;
#   - an account made by Koncierge signs in, its password is in no file, no
#     log, no audit entry and no answer of the API but the one that gives it;
#   - a quota is read back as it was set (and by kafka-configs.sh), then gone;
#   - a purge starts each partition where the preview said (kafka-get-offsets.sh
#     is the oracle), a compacted topic is refused, a copy has the settings and
#     the partitions of its source;
#   - the rights that each request of the security takes, found by trying;
#   - whether Kafka renders super.users, and what Koncierge makes of it;
#   - the line of koncierge check that says whether the ACLs can be read;
#   - the rights that the replay of a topic takes (Read on the source, Write on the target...),
#     found by trying (TestReplayRightsOnARealKafka, in security_replay_test.go).
# TestSecuredCluster (the refusals of a restricted account, over PLAIN) is
# played first, so that the SCRAM account added to the bench does not break it.
#
#   recette/pass-security.sh [image ...]      default: apache/kafka:3.9.2 apache/kafka:4.4.0
#   recette/pass-security.sh mtls [image ...] only the principals that come from client
#                                             certificates (C14.1 of the v15, TestMTLSOnARealKafka:
#                                             the two TLS listeners of the bench that demand a
#                                             certificate, with the key principal and without)
#   recette/pass-security.sh commands [image ...] only the commands that Koncierge gives to copy
#                                             (TestCommandsOnARealKafka: each is pasted in a shell of
#                                             the broker, then the ACLs, the accounts and the quotas are
#                                             read back)
#   recette/pass-security.sh connection [image ...] only what the assistant "Add a cluster" gives to copy
#                                             (TestConnectionCommandsOnARealKafka: the account, then the
#                                             connection with each kind of identity; TestJolokiaRestricted-
#                                             OnARealKafka: the agent reads with its file of restriction. The
#                                             jars are in KC_AGENTS_DIR, not in git)
#
# Needs docker, openssl and Go. The images are never pulled. Each image is a
# pass of about 2 minutes, one after the other; the bench is one broker of
# 256 MB of heap, and the tests run at nice 15 (the workstation is limited by
# its CPU). The tests build their own copy of the binary of Koncierge in a
# temporary directory (TestMain), so neither bin/koncierge nor make build is
# needed, and a server running on bin/koncierge is left alone. Environment:
# KONCIERGE_PASS_DIR is the working directory (/tmp/koncierge-pass-security:
# one log per image stays there). The lines "fact:" of the tests, the findings
# of the run (super.users, the error of DeleteRecords on a compacted topic, the
# iterations of SCRAM, the rights that the requests take), are printed after
# each pass. The script holds the lock of the bench (/tmp/kc-banc-secure.lock) and one place of two
# (/tmp/kc-banc-slot-*.lock): do not wrap it in flock. Whatever happens, the bench is removed at the end. Exit status 0
# when every test passed on every image.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-security}
tests='^(TestSecuredCluster|TestSecurityOnARealKafka|TestReplayRightsOnARealKafka)$'
if [ "${1:-}" = mtls ]; then
	shift
	tests='^TestMTLSOnARealKafka$'
elif [ "${1:-}" = commands ]; then
	shift
	tests='^TestCommandsOnARealKafka$'
elif [ "${1:-}" = connection ]; then
	shift
	tests='^(TestConnectionCommandsOnARealKafka|TestJolokiaRestrictedOnARealKafka)$'
fi
images=("$@")
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
mkdir -p "$work"

# The lock of the bench (shared with the other passes of bench/secure) and one place of two
# for a bench on the machine: the first that is free, else wait.
exec 9> /tmp/kc-banc-secure.lock
flock 9
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() { docker compose -f bench/secure/compose.yaml down -v > /dev/null 2>&1 || true; }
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
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 30m -v \
		-run "$tests" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^(--- |=== RUN|ok|FAIL|PASS)' "$log" | grep -vE '^=== RUN' || true
	echo "findings:"
	grep -E "^ +[a-z_]+_test.go:[0-9]+: fact: " "$log" | sed -E "s/^ +[a-z_]+_test.go:[0-9]+: fact: /  - /" || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z_]+_test.go:[0-9]+: ' "$log" | grep -v 'fact: ' | head -n 30 || true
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
