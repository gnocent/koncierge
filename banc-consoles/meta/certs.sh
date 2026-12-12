#!/usr/bin/env bash
# Makes the certificates of the TLS variant of the bench of the metadata log (compose.tls.yaml) when
# they are missing, expired or within 7 days of their end, as banc-consoles/secure/up.sh does for its
# own: one CA signs the certificate of the nodes (server.pem: key and certificate, for the listener
# CONTROLLER of the four containers, whose names and 127.0.0.1 are its SAN) and the one of Koncierge
# (koncierge.crt and koncierge.key, a client certificate with the CN "koncierge"). The files are in
# banc-consoles/meta/certs (ignored by git, test values used nowhere else).
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p certs
certs_stale() {
	[ -f certs/server.pem ] || return 0
	for f in ca.pem server.crt koncierge.crt; do
		[ -f "certs/$f" ] || return 0
		openssl x509 -checkend 604800 -noout -in "certs/$f" > /dev/null 2>&1 || return 0
	done
	return 1
}
if certs_stale; then
	rm -f certs/*
	openssl req -x509 -newkey rsa:2048 -nodes -keyout certs/ca.key -out certs/ca.pem -subj "/CN=koncierge-meta-ca" -days 30 2> /dev/null
	openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out certs/server.key 2> /dev/null
	openssl req -new -key certs/server.key -out certs/server.csr -subj "/CN=broker" 2> /dev/null
	printf 'subjectAltName=DNS:localhost,DNS:kc-meta-n1,DNS:kc-meta-n2,DNS:kc-meta-n3,DNS:kc-meta-n4,IP:127.0.0.1\n' > certs/san.ext
	openssl x509 -req -in certs/server.csr -CA certs/ca.pem -CAkey certs/ca.key -CAcreateserial -out certs/server.crt -days 30 -extfile certs/san.ext 2> /dev/null
	cat certs/server.key certs/server.crt > certs/server.pem
	openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out certs/koncierge.key 2> /dev/null
	openssl req -new -key certs/koncierge.key -out certs/koncierge.csr -subj "/CN=koncierge" 2> /dev/null
	printf 'extendedKeyUsage=clientAuth\n' > certs/koncierge.ext
	openssl x509 -req -in certs/koncierge.csr -CA certs/ca.pem -CAkey certs/ca.key -CAcreateserial -out certs/koncierge.crt -days 30 -extfile certs/koncierge.ext 2> /dev/null
	chmod 644 certs/*
fi
