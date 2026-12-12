#!/usr/bin/env bash
# Crée les certificats de test du mini-banc s'il n'en a pas, puis le démarre.
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p certs
# One CA signs the certificate of the broker (server.pem: key and chain, for the
# listeners) and those of the clients of the mTLS listeners (a DN each, the key
# and the certificate in two files). Whatever is missing, expired or within 7 days
# of its end (openssl x509 -checkend) makes them all again, so that the files always
# agree and the bench does not break when the 30 days of a first run are over.
certs_stale() {
	[ -f certs/server.pem ] || return 0
	for f in ca.pem server.crt koncierge.crt appli-a.crt appli-b.crt; do
		[ -f "certs/$f" ] || return 0
		openssl x509 -checkend 604800 -noout -in "certs/$f" > /dev/null 2>&1 || return 0
	done
	return 1
}
if certs_stale; then
	rm -f certs/*
	openssl req -x509 -newkey rsa:2048 -nodes -keyout certs/ca.key -out certs/ca.pem -subj "/CN=koncierge-banc-ca" -days 30 2>/dev/null
	openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out certs/server.key 2>/dev/null
	openssl req -new -key certs/server.key -out certs/server.csr -subj "/CN=localhost" 2>/dev/null
	printf 'subjectAltName=DNS:localhost,IP:127.0.0.1\n' > certs/san.ext
	openssl x509 -req -in certs/server.csr -CA certs/ca.pem -CAkey certs/ca.key -CAcreateserial -out certs/server.crt -days 30 -extfile certs/san.ext 2>/dev/null
	cat certs/server.key certs/server.crt > certs/server.pem
	# leaf NAME SUBJECT: the subject is written from the most general RDN to the most
	# specific, so that Kafka (RFC 2253, the most specific first) names it CN=NAME,...
	leaf() {
		openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "certs/$1.key" 2>/dev/null
		openssl req -new -utf8 -key "certs/$1.key" -out "certs/$1.csr" -subj "$2" 2>/dev/null
		printf 'extendedKeyUsage=clientAuth\n' > "certs/$1.ext"
		openssl x509 -req -in "certs/$1.csr" -CA certs/ca.pem -CAkey certs/ca.key -CAcreateserial -out "certs/$1.crt" -days 30 -extfile "certs/$1.ext" 2>/dev/null
	}
	# Koncierge: a simple DN. appli-a: one with a comma-free CN and an organisation.
	# appli-b: two values in one RDN (OU and UID) and letters out of ASCII.
	leaf koncierge "/C=FR/O=Banc/CN=koncierge"
	leaf appli-a "/C=FR/O=Banc/OU=Apps/CN=appli-a"
	leaf appli-b "/C=FR/O=Société Générale/OU=Apps+UID=42/CN=appli-b"
	chmod 644 certs/*
fi
docker compose -f compose.yaml up -d --wait
# The SCRAM account of Koncierge (a test value, see compose.yaml). The broker
# listens before its controller answers: try again for a while.
for _ in $(seq 1 30); do
	if docker exec -e JMX_PORT= -e KAFKA_JMX_PORT= kafka-secure /opt/kafka/bin/kafka-configs.sh --bootstrap-server localhost:9095 \
		--alter --add-config 'SCRAM-SHA-512=[iterations=8192,password=kc-banc]' --entity-type users --entity-name kc > /dev/null 2>&1; then
		exit 0
	fi
	sleep 2
done
echo "up.sh: the SCRAM account kc was not made" >&2
exit 1
