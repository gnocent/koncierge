# Journal

Cette page répond à : qu'a-t-on fait sur ce cluster, et avec quel résultat ?

## Ce que l'écran montre

En haut, ce qui s'est fait sur la période : lectures, gestes, refus, par combien de comptes. Le **Dessin** place les gestes sur
la même frise que les alertes, les événements et les opérations, rangés par **Compte** ou par **Objet**. Le **Tableau** donne
une ligne par entrée.

Chaque entrée nomme l'auteur et la voie : l'interface, le panneau de l'assistant, MCP (avec le nom du jeton) ou un accès de
plateforme. Les changements faits hors de Koncierge qu'il a constatés sont comptés aussi. Les secrets et le contenu des
messages ne sont jamais écrits. Les gestes, lectures et refus sont gardés 365 jours ; les changements constatés autant que les
événements du cluster (180 jours par défaut).

Un geste auquel Kafka n’a pas répondu n’est ni compté en échec ni dit refusé : il est compté à part, « sans réponse », en ambre, et le conseil dit de vérifier sur le cluster avant de le refaire.

## Ce que tu peux faire

- Chercher un compte ou un objet ; garder tes entrées avec **Mes gestes**.
- **Restaurer** un geste : remettre les positions qu'il a changées, ou recréer un consumer group supprimé, après un aperçu.
- Au pied de la colonne : photo, annotation, export.

## Raccourcis

**Audit de tous les clusters** ouvre la [piste de tout le serveur](../audit.md).

## Voir aussi

- [Approbations](approvals.md)
- [Assistant](../assistant.md)
- [Sécurité et approbations](../../3-configure/security-and-approvals.md)
