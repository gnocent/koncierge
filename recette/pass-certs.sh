#!/usr/bin/env bash
# Criteria 7 and 8 of the v17 (the certificates), on a real Kafka, 3.9.2 and 4.4.0: the problem
# cert_expiring, the certificate of the client of Koncierge read again, the read of messages that says
# cluster_unreachable, and koncierge check, on the bench banc-consoles/secure/compose.certs.yaml (one
# broker with six TLS listeners that demand a client certificate, a keystore each). The test is
# TestCertsOnARealKafka (recette/certs_test.go); its certificates are made in Go with the end of validity
# of each case, in a temporary directory (the certificates of the shared bench, certs/, are not touched).
# One subtest per case, run together:
#   a   broker certificate of 20 days: cert_expiring warn, the broker named, the right end, before any
#       cut; reloaded by kafka-configs --alter at 3 days: severe at the next reading
#   b   root > intermediate > leaf where the intermediate ends first: it is the intermediate that is told
#   c1  client certificate of 3 days: severe, the object is the client certificate
#   c2  client certificate that ends while Koncierge runs, replaced on disk, the connections cut (a relay):
#       Koncierge goes on by itself, the collection is healthy again, the problem goes
#   d   broker certificate already ended when Koncierge starts: /issues 200 with reading=false,
#       collection_failed and cert_expiring; koncierge check: failed, expired since, exit 1
#   e   read of messages where the new connections are refused: 502 cluster_unreachable, not 200 empty
#   f   koncierge check on a healthy listener: the ends are those of openssl x509 -enddate
#
#   recette/pass-certs.sh [version ...]      default: 3.9.2 4.4.0 (an argument with a colon is a whole image)
#   recette/pass-certs.sh three [version ...] the bench of THREE brokers (banc-consoles/secure/compose.certs3.yaml, test
#                                             TestCerts3OnARealKafka, recette/certs3_test.go; v21, T10.10 and T10.9):
#     one certificate per broker, each with its own end (5, 12 and 25 days): Koncierge, given the first broker only,
#     tells all three in cert_expiring, nearest first, and koncierge check has a line for each;
#     the authority replaced: the brokers reloaded with certificates of a new authority, the authority file of Koncierge
#     replaced on disk (the old and the new, then the new alone), the connections cut, no restart: the collection resumes
#     in bounded time and no collection_failed lasts (v23); the old file, not replaced, breaks it (the control)
#
# Needs docker, openssl and Go, and the images already here (never pulled). Each version is a pass of about
# 5 minutes (the long wait is the certificate that ends during the run), one after the other; the bench is
# one broker of 256 MB of heap. The script holds the lock of the bench (/tmp/kc-banc-secure.lock, shared
# with the other passes of banc-consoles/secure) and one place of two for a bench on the machine
# (/tmp/kc-banc-slot-1.lock or -2, the one that is free, else it waits): do not wrap it in flock. The test
# runs at nice 15; it builds its own copy of the binary of Koncierge (TestMain). KONCIERGE_PASS_DIR is the
# working directory (/tmp/koncierge-pass-certs: one log per image stays there). The lines "fact:" of the
# test, with the delays measured, are printed after each pass. Whatever happens, the bench is removed at
# the end. Exit status 0 when every case passed on every version.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$PATH:/usr/local/go/bin" GOFLAGS=-buildvcs=false
work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-certs}
images=()
for v in "$@"; do
	case "$v" in
		*:*) images+=("$v") ;;
		*) images+=("apache/kafka:$v") ;;
	esac
done
if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
compose=banc-consoles/secure/compose.certs.yaml
tests='^TestCertsOnARealKafka$'
if [ "${images[0]:-}" = apache/kafka:three ]; then
	images=("${images[@]:1}")
	if [ ${#images[@]} -eq 0 ]; then images=(apache/kafka:3.9.2 apache/kafka:4.4.0); fi
	compose=banc-consoles/secure/compose.certs3.yaml
	tests='^TestCerts3OnARealKafka$'
	work=${KONCIERGE_PASS_DIR:-/tmp/koncierge-pass-certs3}
fi
mkdir -p "$work"

exec 9> /tmp/kc-banc-secure.lock
flock 9
# One place of two: the first that is free, else wait.
exec 7> /tmp/kc-banc-slot-1.lock
exec 8> /tmp/kc-banc-slot-2.lock
until flock -n 7 || flock -n 8; do sleep 5; done

bench_down() { KC_CERTS_DIR=/nonexistent docker compose -f "$compose" down -v --remove-orphans > /dev/null 2>&1 || true; }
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
	KC_KAFKA_IMAGE=$image nice -n 15 go test -tags bench -count=1 -timeout 20m -v \
		-run "$tests" ./recette/ > "$log" 2>&1 || status=$?
	bench_down
	grep -E '^ *(--- |ok|FAIL|PASS)' "$log" || true
	echo "findings:"
	grep -E '^ +certs3?_test.go:[0-9]+: fact: ' "$log" | sed -E 's/^ +certs3?_test.go:[0-9]+: fact: /  - /' || true
	if [ $status -ne 0 ]; then
		echo "the first lines of the failure (the whole log is $log):"
		grep -E '^ +[a-z0-9_]+_test.go:[0-9]+: ' "$log" | grep -vE 'fact: |koncierge check on' | head -n 30 || true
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
