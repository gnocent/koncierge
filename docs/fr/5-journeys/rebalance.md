# Un rééquilibrage de réplicas

Qui et quand : les brokers sont inégalement chargés, ou un broker a été ajouté ou doit être vidé.

1. Ouvre [Écarts](../4-use/physical/gaps.md) : où la charge diffère.
2. Ouvre [Réassignations](../4-use/physical/reassignments.md), **Rééquilibrer…** : choisis les critères et lis l'aperçu et
   ses avertissements.
3. Si le cluster le demande, la requête attend dans [Approbations](../4-use/operations/approvals.md).
4. Suis le travail dans Réassignations ; il apparaît aussi dans l'**Historique** des
   [Opérations](../4-use/operations/operations.md).
5. Une fois terminé, ouvre son bilan, puis **Élire les leaders…**.

## Sur le labo

Le [labo Docker](../2-install/lab.md) rejoue ce cas sur de vrais brokers. `bash lab/scenario.sh unbalance` crée un topic dont les 48 partitions sont toutes sur les brokers 1 et 2 : demandez l'aperçu d'un rééquilibrage du cluster, lancez-le et regardez le broker 3 prendre sa part. `unbalance-reset` supprime le topic.

## Voir aussi

- [Un disque se remplit](disk-filling.md)
- [Un broker est tombé](broker-down.md)
- [Sécurité et approbations](../3-configure/security-and-approvals.md)
