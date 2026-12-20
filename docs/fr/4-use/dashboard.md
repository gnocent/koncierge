# Mon tableau

Cette page répond à : comment composer un tableau à soi, avec les courbes, les classements et les flux que l'on regarde tous les jours ?

Le tableau personnel est une nouveauté de la 0.46. Il ne remplace aucun écran : il rassemble, sur une seule page, les blocs que vous avez choisis ailleurs.

## Deux tableaux, une étoile

- Le tableau d'un cluster, à `/c/{id}/dashboard` : ses blocs parlent de ce cluster.
- Le tableau global, à `/dashboard` : il peut montrer plusieurs clusters, dont l'état des clusters.

Dès que vous avez un tableau, une étoile apparaît dans l'en-tête (« Mon tableau de kafka-prod », « Mon tableau global ») et l'ouvre d'un clic. L'en-tête du tableau dit combien de blocs il compte sur le maximum, et sa hauteur en lignes.

## Le composer en le disant

Le plus simple est de le dire à l'[assistant](assistant.md), au clavier ou à la voix avec le micro du panneau (la dictée est décrite avec l'assistant). Par exemple :

> Mon tableau : mes topics orders, le retard de mes trois consumer groups qui les lisent, et le flux des topics orders vers eux.

Les blocs apparaissent sur la page pendant que l'assistant répond. Vous gardez la main : chaque écriture de l'assistant sur votre tableau s'annule, et il n'écrit que ce tableau, jamais le cluster.

## Le tableau vide

Un cluster sans tableau affiche « Rien d'enregistré » et trois blocs proposés, calculés à partir de la collecte, sans modèle : les consumer groups au plus fort retard, le disque des brokers (maximum) et les topics qui grossissent. Le bouton « Ajouter » en pose un ; la phrase « Dis à l'assistant » donne un exemple à reprendre.

## Épingler

- Sous la courbe d'une mesure dans le temps que montre l'assistant (pas une comparaison ni un classement), le bouton « Épingler » la copie dans votre tableau. Il n'apparaît que si la courbe se traduit telle quelle : une fenêtre de 1 h, 24 h, 7 j ou 15 j jusqu'à maintenant.
- Sur un consumer group, les tuiles « Charge » et « Retard » ont une punaise, au survol, qui fait la même chose ; elle n'apparaît qu'en direct, pas quand vous regardez une date passée.

Une bulle dit où le bloc est allé (« Épinglé à ton tableau de kafka-prod ») et mène au tableau par « Voir ».

## Les gestes

Chaque bloc se règle de ses boutons : Monter, Descendre, « − » (réduire), « + » (agrandir) et Retirer. La flèche ↗ à côté du titre ouvre l'écran de l'objet qu'il montre. Le bouton Annuler défait le dernier changement ; une réponse de l'assistant qui a posé plusieurs blocs s'annule d'un seul coup.

## Les six formes

- **Indicateur** : un chiffre, avec sa petite courbe.
- **Courbe** : une mesure d'un ou plusieurs objets dans le temps (1 h à 15 j).
- **Barres** : un classement d'objets selon une mesure.
- **Carte de chaleur** : beaucoup d'objets contre le temps, en un coup d'œil.
- **Flux** : une répartition entre topics et consumer groups, le retard en couleur.
- **État des clusters** : les problèmes par niveau et la fraîcheur de la collecte, pour tous les clusters que vous voyez.

Limites : 12 blocs et 16 lignes (environ deux écrans) par tableau, et un seul cluster par bloc, sauf l'état des clusters. Au-delà, l'assistant dit de remplacer, retirer ou réduire un bloc.

## Quand l'objet change ou disparaît

- Un objet absent de la collecte : le bloc reste, avec « absent de la collecte depuis le … » ; il ne disparaît pas en silence.
- Un cluster injoignable : le bloc est grisé et porte la date de ses dernières valeurs.
- Un cluster que vous n'avez plus le droit de voir, dans le tableau global : « Non accessible ».

## Côté MCP

Les mêmes gestes existent en MCP : les outils `dashboard_*` lisent et composent le tableau (voir les [outils MCP](../reference/mcp-tools.md)).

## Voir aussi

- [L'assistant](assistant.md)
- [Outils MCP](../reference/mcp-tools.md)
- [Voyager dans le temps](time-travel.md)
