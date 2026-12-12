#!/usr/bin/env bash
# Entrypoint of the SCRAM variant of the bench of the metadata log (compose.scram.yaml).
# The image of Kafka formats the storage in its own scripts, without letting a flag through: no
# --add-scram. On the first start, this script lets the image write its configuration and format
# (its launch script, minus the final exec), formats again with the SCRAM credential, which then
# lands in the bootstrap records of __cluster_metadata, and starts the server. A restart of the
# container finds the storage formatted and only starts the server.
set -euo pipefail
if [ ! -e /tmp/kraft-logs/meta.properties ]; then
	. /etc/kafka/docker/bash-config
	. /etc/kafka/docker/configureDefaults
	. /etc/kafka/docker/configure
	sed 's/^exec .*$/true/' /etc/kafka/docker/launch > /tmp/launch-setup
	. /tmp/launch-setup
	rm -rf /tmp/kraft-logs/*
	/opt/kafka/bin/kafka-storage.sh format -t "$CLUSTER_ID" -c /opt/kafka/config/server.properties \
		--add-scram 'SCRAM-SHA-512=[name=scramreader,password=scramreader-banc]'
fi
exec /opt/kafka/bin/kafka-server-start.sh /opt/kafka/config/server.properties
