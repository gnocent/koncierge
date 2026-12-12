# Un rééquilibrage de réplicas

Qui et quand : les brokers sont inégalement chargés, ou un broker a été ajouté ou doit être vidé.

1. Ouvre [Écarts](../4-use/physical/gaps.md) : où la charge diffère.
2. Ouvre [Réassignations](../4-use/physical/reassignments.md) : choisis le périmètre et lis l'aperçu et ses avertissements.
3. Déclare le travail dans [Opérations](../4-use/operations/operations.md) pour que Koncierge le suive et écrive le rapport.
4. Si le cluster le demande, la requête attend dans [Approbations](../4-use/operations/approvals.md).
5. Après le déplacement, ouvre le rapport dans l'Historique des Opérations, et élis les leaders préférés.

## Voir aussi

- [Un disque se remplit](disk-filling.md)
- [Un broker est tombé](broker-down.md)
- [Sécurité et approbations](../3-configure/security-and-approvals.md)
