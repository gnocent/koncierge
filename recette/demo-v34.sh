#!/usr/bin/env bash
# Starts the demo of the v34 (the frame S0, the pilot of the lot D, the waves 1 and 2: C1, D3, E1, P1, then C2, D4, E2, P2): the simulated clusters and the account of the demo of the v33
# (recette/demo-v33.sh, which this script runs as it is), on a port, two receiver ports and two folders of its own, so
# that the demo of the v33 can stay up beside it. Nothing is real: neither Kafka nor Docker, one local account.
# KONCIERGE_PORT is the port (8139 by default), KONCIERGE_HOST the address put in the links (localhost).
set -euo pipefail
cd "$(dirname "$0")/.."
port=${KONCIERGE_PORT:-8139}
host=${KONCIERGE_HOST:-localhost}
link=http://$host:$port

cat << BLOC
Démo v34, vague 2 (sous-lots C2, D4, E2, P2) après la vague 1 (C1, D3, E1, P1) : mêmes clusters simulés et même compte que la démo v33.
  1. Consommation, Groupes : vues Blocs, Temps, Topologie, Tableau sur un seul écran ; filtres dans le tiroir ; fiche d'un groupe en volets.
     $link/c/demo/org?tab=groups  $link/c/demo/org?tab=groups&as=topology  $link/c/demo/org?tab=groups&as=table
  2. Données, Messages : formulaire de lecture compact (position, coût de la lecture), résultat dessous, détail d'un message à droite.
     $link/c/demo/messages?topic=orders  $link/c/demo/t/orders?tab=messages  $link/c/atelier/messages?topic=orders&mode=produce
  3. Exploitation : Événements (frise ou liste, filtres) et Opérations (En cours, Déclarées, Historique en frise ou tableau avec bilan à droite, Versions).
     $link/c/chronique/events?win=1h  $link/c/chronique/events?win=1h&as=list  $link/c/maintenance/operations  $link/c/maintenance/operations?block=history&as=table&win=24h  $link/c/upgrade/operations?block=versions
  4. Vue physique, fiche d'un broker : Résumé (ce qui passe par lui), Santé, Réplicas (Maintenant, Comparer, Temps, Classement ; fiche d'un réplica à droite), gestes dans la barre.
     $link/c/demo/b/1  $link/c/demo/b/1?tab=health  $link/c/agents/b/1?tab=replicas
  Vague 1, toujours là : $link/c/demo  $link/c/demo/t/orders?tab=partitions  $link/c/atelier/flow  $link/c/racine/alerts
Ce qui suit est le bandeau de la démo v33, dont les liens restent valables sur ce port.

BLOC

export KONCIERGE_PORT=$port KONCIERGE_HOST=$host
export KONCIERGE_WORK=${KONCIERGE_WORK:-/tmp/koncierge-demo-v33-v34}
export KONCIERGE_BUILD=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v33-v34-build}
export KONCIERGE_HOOK_PORT=${KONCIERGE_HOOK_PORT:-18139}
export KONCIERGE_SMTP_PORT=${KONCIERGE_SMTP_PORT:-18140}
exec recette/demo-v33.sh
