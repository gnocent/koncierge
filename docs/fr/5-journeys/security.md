# Sécurité

Qui et quand : la personne qui vérifie les droits, avant un audit ou après un incident.

1. Ouvre [Sécurité](../4-use/organization/security.md) (menu Organisation) : onglets **ACL**, **Comptes** et **Quotas**, tels que Kafka les rapporte maintenant.
2. Dans les ACL, passe **Par compte** et choisis-en un : les ressources qu'il atteint et ses droits.
3. Passe **Par équipe** : les équipes dont les comptes lisent ou écrivent les topics d'une autre, les comptes sans équipe, et ce que tout compte peut lire.
4. Dans **Comptes**, repère ceux qu'aucune ACL ne nomme et, dans le bloc **Certificats**, les noms qu'aucun listener ne donne : leurs ACL ne servent à rien. [**Essayer un certificat…**](../4-use/organization/accounts-by-certificate.md) dit le nom que Kafka donne à celui que tu as en main.
5. Ouvre [Événements](../4-use/operations/events.md) : les changements d'ACL faits hors de Koncierge y apparaissent.
6. Ouvre le [Journal](../4-use/operations/journal.md) : qui a changé quoi à travers Koncierge.

## Voir aussi

- [Approbations](../4-use/operations/approvals.md)
- [Sécurité et approbations](../3-configure/security-and-approvals.md)
- [Masquage](../3-configure/masking.md)
