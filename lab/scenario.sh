#!/usr/bin/env bash
# Drives the Koncierge lab (lab/compose.yaml): start, stop, and incidents to watch in Koncierge.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
dc() { docker compose -f "$here/compose.yaml" "$@"; }
# The same with the Koncierge service of the profile koncierge.
dca() { dc --profile koncierge "$@"; }

# Refuses to go on when something already listens on the port Koncierge will publish (8090), and says who, when it can be known.
check_port() {
  # The Koncierge of the lab already runs: the port is its own, up-all only rebuilds and restarts it.
  [ -z "$(dca ps -q koncierge 2> /dev/null)" ] || return 0
  (exec 3<> /dev/tcp/127.0.0.1/8090) 2> /dev/null || return 0
  local who=""
  if command -v ss > /dev/null; then
    who="$(ss -Htlnp 'sport = :8090' 2> /dev/null | head -n 1 | grep -o 'users:(.*)' || true)"
  fi
  echo "Port 8090 is already in use on this machine${who:+ by $who} (a koncierge serve started by hand?). Stop it first, then run up-all again." >&2
  exit 1
}

case "${1:-}" in
  up)
    dc up -d --wait
    echo "Lab is up: 3 brokers at localhost:19092,19093,19094. Start Koncierge with lab/koncierge.yaml and open http://127.0.0.1:8090."
    ;;
  up-all)
    check_port
    dca up -d --build --wait
    echo "Lab is up with Koncierge in a container: 3 brokers at localhost:19092,19093,19094. Open http://127.0.0.1:8090."
    ;;
  down)
    dca down -v
    echo "Lab stopped and erased."
    ;;
  status)
    dca ps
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
  disk-fills)
    # One replica on broker 3, nothing deleted by retention; filled by volume (df), up to about 90%: never 100%, the KRaft log shares the volume.
    kt() { dc exec -T -e KAFKA_HEAP_OPTS="-Xms32m -Xmx96m" kafka-3 /opt/kafka/bin/"$@"; }
    used() { dc exec -T kafka-3 df -Pk /tmp/kraft-logs | awk 'NR==2{print $3, $2}'; }
    kt kafka-topics.sh --bootstrap-server kafka-3:9092 --create --if-not-exists --topic lab-fill --replica-assignment 3 --config min.insync.replicas=1 --config retention.ms=-1 --config retention.bytes=-1 > /dev/null
    for _ in 1 2 3 4 5 6 7 8; do
      read -r u t <<< "$(used)"
      [ $((u * 100 / t)) -lt 88 ] || break
      kt kafka-producer-perf-test.sh --topic lab-fill --num-records $(((t * 90 / 100 - u) * 1024 / 1000)) --record-size 1000 --throughput -1 --producer-props bootstrap.servers=kafka-3:9092 > /dev/null
    done
    read -r u t <<< "$(used)"
    echo "Broker 3 (rack lab-c): its disk is $((u * 100 / t))% full. In Koncierge, look at the problems and the brokers: disk_full rises within a minute."
    ;;
  disk-frees)
    dc exec -T -e KAFKA_HEAP_OPTS="-Xms32m -Xmx96m" kafka-1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka-1:9092 --delete --if-exists --topic lab-fill > /dev/null
    echo "Topic lab-fill deleted: the space comes back in about 60 s (Kafka deletes the files after a delay). In Koncierge, watch the disk of broker 3 fall."
    ;;
  unbalance)
    # 48 partitions, 2 replicas, all on brokers 1 and 2: broker 3 holds nothing of it, and the cluster is unbalanced enough
    # (113, 113 and 65 replicas) for a rebalance to have something to do (its tolerance is 10%).
    kt() { dc exec -T -e KAFKA_HEAP_OPTS="-Xms32m -Xmx96m" kafka-1 /opt/kafka/bin/"$@"; }
    kt kafka-topics.sh --bootstrap-server kafka-1:9092 --create --if-not-exists --topic lab-uneven --replica-assignment "$(printf '1:2,2:1,%.0s' $(seq 24) | sed 's/,$//')" --config min.insync.replicas=1 > /dev/null
    kt kafka-producer-perf-test.sh --topic lab-uneven --num-records 6000 --record-size 200 --throughput -1 --producer-props bootstrap.servers=kafka-1:9092 > /dev/null
    echo "Topic lab-uneven (48 partitions, 2 replicas) sits on brokers 1 and 2 only: broker 3 holds far fewer replicas and leaders. In Koncierge, preview a rebalance of the cluster, launch it and watch broker 3 take its share."
    ;;
  unbalance-reset)
    dc exec -T -e KAFKA_HEAP_OPTS="-Xms32m -Xmx96m" kafka-1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka-1:9092 --delete --if-exists --topic lab-uneven > /dev/null
    echo "Topic lab-uneven deleted."
    ;;
  *)
    cat <<USAGE
Usage: lab/scenario.sh <command>
  up              start the lab (3 brokers, topics, producer, 2 consumer groups); Koncierge runs on this machine
  up-all          start the lab and build and start Koncierge in a container (http://127.0.0.1:8090)
  down            stop the lab (Koncierge container and volume included) and erase its data
  status          list the containers
  group-stalls    stop the billing consumer: the lag of group billing grows
  group-recovers  start it again
  broker-down     stop broker 2: partitions become under-replicated
  broker-back     start it again
  disk-fills      fill the disk of broker 3 to about 90% (topic lab-fill): problem disk_full
  disk-frees      delete lab-fill: the space comes back after about 60 s
  unbalance       create topic lab-uneven, all its replicas on brokers 1 and 2: to rebalance in Koncierge
  unbalance-reset delete lab-uneven
USAGE
    ;;
esac
