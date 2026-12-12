# Sécurité

Cette page répond à : quelles ACL, quels comptes et quels quotas Kafka rapporte-t-il maintenant, et que peut faire un principal ?

## Ce que l'écran montre

Le cluster tel que Kafka le dit maintenant. L'écran n'a pas d'historique. Trois onglets : **ACL**, **Comptes** (comptes SCRAM :
nom, mécanisme, itérations, jamais un secret) et **Quotas**. Le bouton **Droits d’un principal…** liste chaque ressource
atteinte par les ACL qui le nomment. Vues : **Flux des droits** et **Tableau**. Les pages de topic et de groupe ont une
section « Qui y a accès ».

## Comment lire

Les droits sont calculés comme le fait l'autorizer standard de Kafka : un refus l'emporte ; Read, Write, Delete et Alter
autorisent Describe. Ce que Koncierge ne peut pas savoir (les super users), il le dit au lieu de le deviner. Une partie qui
ne peut pas être lue dit pourquoi (pas d'autorizer, un droit manquant) au lieu de s'afficher vide. Un changement d'ACL fait
hors de Koncierge apparaît dans les [Événements](../operations/events.md).

## Ce que tu peux faire

- Filtrer par principal, ressource, opération ou équipe.
- Sur un cluster ouvert aux actions de sécurité : **Nouvelle ACL…**, **Compte…**, **Quota…** et les suppressions
  correspondantes ; créer ou supprimer des ACL (aussi depuis une recette de producteur ou de consommateur), créer, réinitialiser
  ou retirer des comptes SCRAM, poser ou retirer des quotas. L'aperçu dit qui gagne et perd des droits ; un changement qui
  verrouillerait Koncierge est refusé. Le mot de passe n'est montré qu'une fois.
- L'assistant peut préparer une ACL, jamais l'exécuter.

## Voir aussi

- [Sécurité et approbations](../../3-configure/security-and-approvals.md)
- [Approbations](../operations/approvals.md)
- [Assistant](../assistant.md)
