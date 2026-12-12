#!/usr/bin/env bash
# Starts the demo of the v28 (the redesign of the screens): the same set and the same server as the demo of the v25
# (recette/demo-v25.sh: the cluster `large` of 16 days of the preset cycle-calm, shifted to end now, its last hours replayed with
# their incidents), built from this worktree, on its own port and folders so that it can run beside another demo.
# KONCIERGE_PORT is the port (8128 by default), KONCIERGE_WORK and KONCIERGE_BUILD its folders under /tmp; every other variable of
# demo-v25.sh applies. One local account, ops, password demo-historique-pass (simulated data, no real secret).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
export KONCIERGE_PORT=${KONCIERGE_PORT:-8128}
export KONCIERGE_WORK=${KONCIERGE_WORK:-/tmp/koncierge-demo-v28}
export KONCIERGE_BUILD=${KONCIERGE_BUILD:-/tmp/koncierge-demo-v28-build}
cat <<'BLOC'
Démo v28, lots 1 à 6 bis. Ce qui change :
  - vue d'ensemble : cartes de santé des brokers (relatives au plus chargé, point chaud, « Si ça tombe »), six blocs, onglet Évolution ;
  - Topics et Familles : six blocs, vue Temporel (heatmap sur la période de la frise) ; page d'un topic : partitions en micro-courbes,
    taille et consommateurs actifs dans le temps, heatmap des partitions ;
  - Consommateurs : six blocs, vue Temporel ; page d'un groupe ouverte sur le Flux, treemap des topics lus, rééquilibrages en bandes,
    croisement groupe × topic (Partitions, Frise du log, Rétention) ;
  - Flux : un clic zoome sans sortir (Logique / Physique, détail des consommateurs, topics d'une famille), micro-courbe par nœud,
    panneau de sorties avec raccourcis, retard en temps au débit lu de référence ;
  - débit par broker sans agents estimé « ≈ » ; registre : erreurs en français, alertes, journal, exports, fuseau horaire.
À regarder : la vue d'ensemble (Carte puis Évolution), le Flux, Topics en vue Temporel sur 7 jours, la page d'un groupe, puis un croisement.

BLOC
# The 16 days of cycle-calm produced with the series of the lot 6 (part_bytes, part_readers, group_parts, broker_est).
export KONCIERGE_DATASET=${KONCIERGE_DATASET:-../Koncierge-donnees/2026-11-23-cycle-16j-v28/brut}
exec "$here/demo-v25.sh" "$@"
