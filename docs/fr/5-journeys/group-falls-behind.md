# Un groupe prend du retard

Qui et quand : une alerte dit qu'un consumer group est en retard, bloqué ou se rééquilibre en boucle.

1. Ouvre [Alertes](../4-use/operations/alerts.md) : lis le diagnostic de l'alerte du groupe.
2. Ouvre [Consumer groups](../4-use/consumption/groups.md) puis le groupe : état, membres, retard par partition.
3. Vérifie si un broker était en cause dans les [Événements](../4-use/operations/events.md) autour du début.
4. Compare le groupe à une date plus ancienne ([voyage dans le temps](../4-use/time-travel.md)) pour voir quand cela a commencé.
5. Si la rétention risque d'emporter des données non lues, prévois le correctif depuis la page du groupe et lis l'aperçu.

## Sur le labo

Le [labo Docker](../2-install/lab.md) rejoue ce cas sur de vrais brokers. `bash lab/scenario.sh group-stalls` arrête le consommateur `billing` pendant que le producteur continue : le problème `stopped_with_lag` se lève en une minute. `group-recovers` le redémarre.

## Voir aussi

- [Astreinte](on-call.md)
- [Flux](../4-use/consumption/flow.md)
- [Équipe applicative](app-team.md)
