#!/usr/bin/env bash
# Trafic continu et consumer groups du banc (lancé après seed.sh, détaché) :
#  - clickstream : 60 msg/s produits, groupe clickstream-agg limité à 30 msg/s (lag croissant) ;
#  - orders : groupe billing à deux membres, à jour ; groupe analytics consommé
#    partiellement puis arrêté (lag figé, groupe vide) ;
#  - payments : groupe payments-svc, à jour.
# Arrêt : pkill -f "[k]c-harness"
# Après un redémarrage de WSL : traffic.sh reprise (trafic seul, analytics garde son retard).
H=/tmp/kc-harness
B=localhost:29092
L=/tmp/kc-traffic
mkdir -p $L
if [ "$1" != reprise ]; then
  "$H" consume --bootstrap $B --group analytics --topics orders --max-rate 40 --control 127.0.0.1:8290 > $L/analytics.log 2>&1 &
  A=$!
  sleep 25
  kill $A
fi
"$H" produce --bootstrap $B --topic clickstream --phases "steady:60:1h" --repeat --journal $L/clickstream.journal > $L/produce.log 2>&1 &
"$H" consume --bootstrap $B --group clickstream-agg --topics clickstream --max-rate 30 --control 127.0.0.1:8291 > $L/agg.log 2>&1 &
"$H" consume --bootstrap $B --group billing --topics orders --control 127.0.0.1:8292 > $L/billing1.log 2>&1 &
"$H" consume --bootstrap $B --group billing --topics orders --control 127.0.0.1:8293 > $L/billing2.log 2>&1 &
"$H" consume --bootstrap $B --group payments-svc --topics payments --control 127.0.0.1:8294 > $L/payments.log 2>&1 &
wait
