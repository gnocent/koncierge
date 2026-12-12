# Opérations

Cette page répond à : quelle maintenance est déclarée ou en cours sur le cluster, et comment s'est-elle passée ?

## Ce que l'écran montre

Trois volets (**En cours**, **Déclarées**, **Historique**) :

- **En cours** : l'opération suivie unité par unité (un broker, une machine ou un rack), avec le conseil du moment.
- **Déclarées** : les opérations programmées, en cours ou finies.
- **Historique** : tout ce qui s'est passé, déclaré ou non, en **Frise** ou en **Tableau**. Rangées : Déclarées,
  Réassignations, Hors de Koncierge, Redémarrages vus. Une barre ouvre son rapport à droite.

Genres que tu peux déclarer : Rolling restart, Correctifs du système, Montée de version. Déclarer n'écrit rien sur le cluster.

## Comment lire

L'origine dit qui a lancé un changement : Déclarée, Lancée par Koncierge, ou Hors de Koncierge (changements de réplicas vus
sans déclaration). Un redémarrage que personne n'a déclaré est quand même vu et contrôlé : Parti, Rattrape, Contrôlé,
À regarder. Un rapport liste ce qui s'est passé autour pendant la fenêtre : redémarrages, brokers partis, répertoires de logs
changés, groupes qui se sont rééquilibrés.

## Ce que tu peux faire

- Déclarer une opération (opérateurs), la terminer, ou marquer un redémarrage comme vu.
- Partir d'ici : **Déclarer une opération**, **Élire les leaders** (aperçu d'abord ; grisé sur un cluster fermé aux
  actions), ou **Rééquilibrer**, qui ouvre les Réassignations avec leur périmètre et leur aperçu.
- Filtrer l'historique par origine.

## Voir aussi

- [Réassignations](../physical/reassignments.md)
- [Événements](events.md)
- [Parcours : rééquilibrer](../../5-journeys/rebalance.md)
