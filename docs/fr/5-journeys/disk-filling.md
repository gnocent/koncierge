# Un disque se remplit

Qui et quand : une alerte de disque, ou une projection qui atteint le plein en quelques jours.

1. Ouvre [Racks et brokers](../4-use/physical/overview.md), voir par **Disque** : le broker et le remplissage de son disque.
2. Ouvre [Écarts](../4-use/physical/gaps.md) : ce broker est-il plus chargé que les autres ?
3. Ouvre [Topics](../4-use/data/topics.md) : quels topics pèsent le plus et grossissent le plus vite.
4. Choisis : déplacer des réplicas dans [Réassignations](../4-use/physical/reassignments.md), ou réduire la rétention depuis
   la fiche du topic, onglet **Configuration** ; les deux passent par un aperçu.
5. Relis le disque après le déplacement.

## Sur le labo

Le [labo Docker](../2-install/lab.md) rejoue ce cas sur de vrais brokers. `bash lab/scenario.sh disk-fills` remplit le disque du broker 3 à environ 90 % : le problème `disk_full` se lève en une minute. `disk-frees` rend l'espace.

## Voir aussi

- [Capacité](capacity.md)
- [Disque plein](../2-install/full-disk.md)
- [Rééquilibrage](rebalance.md)
