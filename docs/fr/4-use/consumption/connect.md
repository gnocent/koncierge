# Connect

Les connecteurs des clusters Kafka Connect déclarés.

## Ce que l'écran montre

Les connecteurs en **Tuiles**, **Par worker** ou en **Tableau**, avec des tuiles pour les états (En échec, En pause, En marche,
Autres états) et les clusters Connect qui répondent. Un connecteur s'ouvre en quatre volets : **Résumé** (tâches, échecs,
causes probables, retard de son groupe), **Flux** (un dessin et un tableau, avec les positions), **Configuration** (secrets
masqués, jamais relus en clair) et **Activité** (son historique sur la période). Un sink est relié à son groupe et à ses
topics. Les échecs des 7 derniers jours sont comptés.

Un connecteur ou une tâche qui échoue, un Connect qui ne répond pas, un sink qui remplit sa dead letter queue, des tâches
laissées sans assignation et un worker qui ne sert rien sont des problèmes.

## Ce que tu peux faire

Quand le cluster est ouvert aux actions, chacune avec un aperçu de ce qui change dans la configuration (clés ajoutées,
changées, retirées) : **Créer un connecteur**, **Redémarrer N échecs…** et **Gestes par lot…** depuis la liste ; sur un
connecteur **Redémarrer**, **Mettre en pause** (puis Reprendre), **Arrêter**, **Modifier**, **Positions**, **Copier la
configuration** et **Supprimer** ; une tâche a son propre Redémarrer.

## Raccourcis

Un connecteur ouvre ses topics et son groupe ; leurs pages nomment à leur tour leurs connecteurs.

## Voir aussi

- [Consumer groups](groups.md)
- [Kafka Connect](../../3-configure/kafka-connect.md)
- [Topics](../data/topics.md)
