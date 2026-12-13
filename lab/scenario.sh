#!/usr/bin/env bash
# Drives the Koncierge lab (lab/compose.yaml): start, stop, and two incidents to watch in Koncierge.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
dc() { docker compose -f "$here/compose.yaml" "$@"; }

case "${1:-}" in
  up)
    dc up -d --wait
    echo "Lab is up: 3 brokers at localhost:19092,19093,19094. Start Koncierge with lab/koncierge.yaml and open http://127.0.0.1:8090."
    ;;
  down)
    dc down -v
    echo "Lab stopped and erased."
    ;;
  status)
    dc ps
    ;;
  group-stalls)
    dc stop consumer-billing
    echo "Group billing stopped reading orders: its lag grows. In Koncierge, look at Groups (billing) and the problems of the cluster."
    ;;
  group-recovers)
    dc start consumer-billing
    echo "Group billing reads again: its lag shrinks back. In Koncierge, watch the lag of billing fall."
    ;;
  broker-down)
    dc stop kafka-2
    echo "Broker 2 (rack lab-b) stopped: its partitions are under-replicated. In Koncierge, look at the problems and the brokers."
    ;;
  broker-back)
    dc start kafka-2
    echo "Broker 2 is back and catches up. In Koncierge, watch the under-replicated partitions clear."
    ;;
  *)
    cat <<USAGE
Usage: lab/scenario.sh <command>
  up              start the lab (3 brokers, topics, producer, 2 consumer groups)
  down            stop the lab and erase its data
  status          list the containers
  group-stalls    stop the billing consumer: the lag of group billing grows
  group-recovers  start it again
  broker-down     stop broker 2: partitions become under-replicated
  broker-back     start it again
USAGE
    ;;
esac
