# Un broker est tombé

Qui et quand : un broker, un hôte ou un rack ne répond plus.

1. Ouvre [Alertes](../4-use/operations/alerts.md) : l'alerte racine, avec sous elle les alertes qui coïncident.
2. Ouvre [Racks et brokers](../4-use/physical/overview.md) : quel broker, quel hôte, quel rack, et les partitions sans leader.
3. Ouvre [Événements](../4-use/operations/events.md) : depuis quand, et ce qui a changé d'autre.
4. Ouvre [Comparer deux dates](../4-use/physical/compare.md) : avant et après la perte, leaders et réplicas.
5. Si l'arrêt était prévu, suis-le dans [Opérations](../4-use/operations/operations.md).

## Sur le labo

Le [labo Docker](../2-install/lab.md) rejoue ce cas sur de vrais brokers. `bash lab/scenario.sh broker-down` arrête le broker 2 : le problème `broker_lost` se lève en 30 secondes. `broker-back` le redémarre.

## Voir aussi

- [Astreinte](on-call.md)
- [Rééquilibrage](rebalance.md)
- [Réassignations](../4-use/physical/reassignments.md)
