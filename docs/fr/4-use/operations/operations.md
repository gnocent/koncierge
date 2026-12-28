# Opérations

Cette page répond à : quelle maintenance est en cours sur le cluster, et quelles interventions ont eu lieu ?

## Ce que l'écran montre

- **En cours** : l'opération déclarée, suivie broker par broker, avec **Que faire ?**. Ses alertes attendues sont retenues.
- **Historique** : toutes les interventions, déclarées ou non. En haut, les redémarrages jamais déclarés, les opérations
  déclarées et celles lancées ici. En **Dessin**, une frise (Déclarées, Lancées ici, Redémarrages vus, Hors de Koncierge) à côté
  des alertes, des événements et des gestes ; ou en **Tableau**.

Genres que tu peux déclarer : Rolling restart, Correctifs du système, Montée de version. Déclarer n'écrit rien sur le cluster.
Un redémarrage que personne n'a déclaré est quand même vu et contrôlé.

## Ce que tu peux faire

- **Déclarer une opération** (opérateurs) ou la terminer.
- **Élire les leaders** (aperçu d'abord) ou **Rééquilibrer**, qui ouvre les réassignations.
- Sur une intervention choisie : **Bilan complet** (ce qui s'est passé autour pendant la fenêtre), ou l'annoter.

## Raccourcis

**Versions** ouvre les versions des brokers, **Événements au même moment** les [événements](events.md).

## Voir aussi

- [Réassignations](../physical/reassignments.md)
- [Événements](events.md)
- [Parcours : rééquilibrer](../../5-journeys/rebalance.md)
