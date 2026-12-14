# Un rééquilibrage de réplicas

Qui et quand : les brokers sont inégalement chargés, ou un broker a été ajouté ou doit être vidé.

1. Ouvre [Écarts](../4-use/physical/gaps.md) : où la charge diffère.
2. Ouvre [Réassignations](../4-use/physical/reassignments.md) : choisis le périmètre et lis l'aperçu et ses avertissements.
3. Déclare le travail dans [Opérations](../4-use/operations/operations.md) pour que Koncierge le suive et écrive le rapport.
4. Si le cluster le demande, la requête attend dans [Approbations](../4-use/operations/approvals.md).
5. Après le déplacement, ouvre le rapport dans l'Historique des Opérations, et élis les leaders préférés.

## Sur le labo

Le [labo Docker](../2-install/lab.md) rejoue ce cas sur de vrais brokers. `bash lab/scenario.sh unbalance` crée un topic dont les 48 partitions sont toutes sur les brokers 1 et 2 : demandez l'aperçu d'un rééquilibrage du cluster, lancez-le et regardez le broker 3 prendre sa part. `unbalance-reset` supprime le topic.

## Voir aussi

- [Un disque se remplit](disk-filling.md)
- [Un broker est tombé](broker-down.md)
- [Sécurité et approbations](../3-configure/security-and-approvals.md)
