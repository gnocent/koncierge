# Journal

Cette page répond à : qui a fait quoi sur ce cluster, d'où, et avec quel résultat ?

## Ce que l'écran montre

La piste d'audit du cluster : gestes, lectures et refus, gardés 365 jours ; les changements constatés sont gardés aussi
longtemps que les événements de chaque cluster (180 jours par défaut). Vues : **Frise** et **Tableau**, avec des comptes par
heure ou par jour, par qui et par où. Indicateurs : Tous, Gestes, Lectures, Changements constatés, Refus, Rétention. Types
d'action : Topics, Consumer groups et positions, ACL et quotas, Connect, Schémas, Messages, Réassignations et rejeux,
Approbations, Plateforme.

## Comment lire

Chaque entrée nomme l'auteur et la voie : l'interface, le panneau de l'assistant, MCP (avec le nom du jeton), ou un accès de
plateforme. Les changements faits hors de Koncierge qu'il a constatés sont comptés aussi. Les secrets et le contenu des
messages ne sont jamais écrits.

## Ce que tu peux faire

- Filtrer par genre, auteur ou texte ; cliquer sur une colonne des comptes pour garder cette période.
- **Mes actions** garde tes propres entrées ; **Tous mes clusters** ouvre la même liste sur tous les clusters.
- **Restaurer** sur une ligne de geste remet les positions qu'il a changées, ou recrée un groupe supprimé, après un aperçu.
- Exporter la liste.

La piste de tout le serveur est l'écran [audit](../audit.md).

## Voir aussi

- [Approbations](approvals.md)
- [Assistant](../assistant.md)
- [Sécurité et approbations](../../3-configure/security-and-approvals.md)
