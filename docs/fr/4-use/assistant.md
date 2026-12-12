# Assistant

Cette page répond à : que voit l'assistant IA, que peut-il proposer, et comment le brancher ?

L'assistant est facultatif et éteint par défaut. C'est un panneau de l'interface qui répond à vos questions en langage naturel.

## Ce qu'il voit

Avec les droits d'un lecteur : l'état du cluster, d'un groupe ou d'un topic, leur historique, le guide, les notes que vous
pouvez lire, les ACL, les quotas et les équipes. La topologie, les noms et les chiffres peuvent aller vers le point d'accès
du modèle ; le contenu des messages, jamais. Chaque appel d'outil va au [Journal](operations/journal.md).

## Ce qu'il peut proposer

- Ouvrir un écran, filtré, avec un lien que vous suivez.
- Préparer un plan (une ACL, une réassignation, un reset...) : le lien ouvre le panneau habituel, formulaire déjà rempli.
- Commenter une alerte confirmée en trois à cinq phrases, signées du nom du modèle.

## Ce qu'il ne fait jamais

Il n'agit jamais seul : vous lisez l'aperçu et confirmez dans le panneau habituel, qui peut demander un
[second opérateur](operations/approvals.md). Il ne voit jamais les mots de passe SCRAM. Les notes, les alertes et les noms
sont pour lui des données, jamais des instructions.

## Brancher un modèle

Indiquez un point d'accès compatible OpenAI (`url`, `model`, `api_key_file`) dans les réglages. Sans modèle, les diagnostics
d'alerte sont tout de même écrits, sans modèle. Voir la [configuration](../3-configure/yaml-and-database.md) ; les mêmes
outils sont servis en MCP, listés dans les [outils MCP](../reference/mcp-tools.md).

## Voir aussi

- [Outils MCP](../reference/mcp-tools.md)
- [Alertes](operations/alerts.md)
- [Notes](organization/notes.md)
