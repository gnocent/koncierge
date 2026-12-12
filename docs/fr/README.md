# Documentation de Koncierge

Koncierge est un seul binaire qui collecte ce que font vos clusters Kafka, le garde en local pendant 15 jours et le montre sous forme de flux,
de cartes et de frises, avec une API REST et un accès MCP pour les assistants. Cette page dit par où commencer.

## Commencer ici, selon votre profil

| Vous êtes… | Commencez par |
|---|---|
| en train de découvrir le produit | [Comment ça marche](1-understand/how-it-works.md), puis [ce que ça fait](1-understand/what-it-does.md) |
| sur le point de l'installer | [Prérequis](2-install/requirements.md), puis [premier démarrage](2-install/first-run.md) |
| d'astreinte, quelque chose ne va pas | [Parcours d'astreinte](5-journeys/on-call.md) |
| en charge d'applications sur Kafka | [Parcours équipe applicative](5-journeys/app-team.md) |
| en train de planifier la capacité | [Parcours capacité](5-journeys/capacity.md) |
| responsable des accès et de la sécurité | [Parcours sécurité](5-journeys/security.md) |
| en train de brancher un assistant ou un script | [Outils MCP](reference/mcp-tools.md), [API REST](reference/rest-api.md) |

## Les cinq parties

1. [Comprendre](1-understand/README.md) : comment ça marche, ce que ça fait, l'échelle, l'empreinte, les limites.
2. [Installer](2-install/README.md) : prérequis, premier démarrage, ajout d'un cluster, connexion, contrôle, déploiement, sauvegarde.
3. [Configurer](3-configure/README.md) : réglages, alertes et seuils, courrier, exports, sécurité, masquage, schémas, Connect,
   métriques, certificats.
4. [Utiliser](4-use/README.md) : les cinq menus et une fiche par écran, l'assistant, le voyage dans le temps.
5. [Parcours](5-journeys/README.md) : par profil et par situation, où regarder et quoi faire.

Voir aussi : la [référence](reference/README.md) (API REST, outils MCP, configuration) et le [développement](develop.md).
