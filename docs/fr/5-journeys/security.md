# Sécurité

Qui et quand : la personne qui vérifie les droits, avant un audit ou après un incident.

1. Ouvre [Sécurité](../4-use/organization/security.md) (menu Organisation) : onglets **ACL**, **Comptes** et **Quotas**, tels que Kafka les rapporte maintenant.
2. Dans les ACL, passe **Par compte** et choisis-en un : les ressources qu'il atteint et ses droits.
3. Repère les comptes qu'aucune ACL ne nomme, et les ACL qui refusent.
4. Ouvre [Événements](../4-use/operations/events.md) : les changements d'ACL faits hors de Koncierge y apparaissent.
5. Ouvre le [Journal](../4-use/operations/journal.md) : qui a changé quoi à travers Koncierge.

## Voir aussi

- [Approbations](../4-use/operations/approvals.md)
- [Sécurité et approbations](../3-configure/security-and-approvals.md)
- [Masquage](../3-configure/masking.md)
