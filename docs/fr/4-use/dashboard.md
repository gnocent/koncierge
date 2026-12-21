# Mon tableau

Cette page répond à : comment composer un tableau à soi, avec les courbes, les classements et les flux que l'on regarde tous les jours ?

Le tableau personnel est une nouveauté de la 0.46. Il ne remplace aucun écran : il rassemble, sur une seule page, les blocs que vous avez choisis ailleurs.

![Un tableau de cluster : les brokers par rack remplis à leur disque, les topics en treemap de leur débit de messages, le fil d'un topic avec son retard sur l'axe, et une petite courbe par broker](../../assets/dashboard-fr.png)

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

À partir de 900 px de large, le tableau se compose à la main. Glissez un bloc pour le déplacer : un cadre en tirets montre où il tombera, les voisins s'écartent, et le tableau reste tassé vers le haut, sans chevauchement. La poignée du coin en bas à droite le retaille case par case, entre les bornes de sa forme ; une bulle donne la taille. Au clavier, sur un bloc sélectionné : les flèches le déplacent, Maj + flèches le retaillent, Suppr le retire. Au survol, il reste le bouton Retirer. La flèche ↗ à côté du titre ouvre l'écran de l'objet qu'il montre. Le bouton Annuler défait le dernier changement ; une réponse de l'assistant qui a posé plusieurs blocs s'annule d'un seul coup. Un geste qui ferait dépasser 16 rangées est refusé, et la page le dit. La composition se fait à la souris ou au clavier ; au doigt, le tableau se lit.

Sous 900 px, le tableau se lit sans se composer : une colonne, de haut en bas.

## La vue mur

Le bouton Vue mur montre tout le tableau dans l'écran, sans défilement ni geste, et relit ses blocs chaque minute ; Quitter ou Échap en sort. Elle sert sur un écran d'équipe.

## Les douze formes

- **Indicateur** : un chiffre, avec sa petite courbe.
- **Courbe** : une mesure d'un ou plusieurs objets dans le temps (1 h à 15 j).
- **Barres** : un classement d'objets selon une mesure.
- **Carte de chaleur** : beaucoup d'objets contre le temps, en un coup d'œil.
- **Flux** : une répartition entre topics et consumer groups, le retard en couleur.
- **État des clusters** : les problèmes par niveau et la fraîcheur de la collecte, pour tous les clusters que vous voyez.
- **Mini-courbes** : une petite courbe par objet, côte à côte, pour comparer d'un coup d'œil les brokers ou les racks d'un cluster. Toutes les courbes partagent une échelle ; demandez « chacune son échelle » pour voir plutôt la forme de chacune.
- **Treemap** : les topics en tuiles. La surface est la mesure (taille, messages ou octets par seconde), la couleur est la croissance de la taille sur la fenêtre du bloc. Les topics d'une même famille (le préfixe avant le premier point) sont dans un même cadre ; un petit bloc ne montre que les familles.
- **Topologie** : les racks en cadres et les brokers en tuiles remplies à leur mesure (disque, leaders, trafic, partitions hors ISR), un broker arrêté hachuré. Elle montre toujours tous les brokers du cluster. Dans une grande tuile, la courbe part de zéro : le disque se lit de 0 à 100 % de la capacité du broker, les autres mesures sur une échelle commune à tout le bloc. Au survol, toute courbe du tableau dit la valeur et l'heure du point sous le pointeur.
- **Fil** : la production et la lecture d'un topic, ou d'un consumer group, sur une même ligne de temps. La production est au-dessus de l'axe, la lecture en dessous, et le retard se dessine sur l'axe : on voit quand un lecteur décroche et quand il rattrape. Un topic montre chacun de ses lecteurs ; un groupe montre l'ensemble des topics qu'il lit. Fenêtre de 1 h, 24 h ou 7 j.
- **Frise d'événements** : ce qui s'est passé sur le cluster, en cinq couloirs : alertes, brokers, topics, opérations, notes. Un épisode qui dure est un trait, un événement ponctuel une pastille, un épisode encore ouvert va jusqu'au bord droit. Un clic sur une marque ouvre le journal des événements à cet instant. Fenêtre de 24 h, 7 j ou 15 j ; au-delà de 200 entrées la frise garde les plus récentes et le dit.
- **Saturation** : le temps qu'il reste avant qu'un disque soit plein, d'après la tendance mesurée : la part occupée, « plein dans N jours » et la date. Par broker, par rack (le disque le plus proche du plein parmi les siens) ou par machine (ses systèmes de fichiers, quand plusieurs brokers en partagent un). Les disques stables ou en baisse sont comptés, pas dessinés. Le bloc dit quand la projection est coupée dans les réglages du cluster, et quand les mesures sont trop jeunes pour projeter.

Limites : 12 blocs et 16 lignes (environ deux écrans) par tableau, et un seul cluster par bloc, sauf l'état des clusters. Quand les 16 lignes sont pleines, un bloc ajouté par l'assistant fait de la place : il raccourcit les autres, jamais sous le minimum de leur forme, et prend une taille plus petite s'il le faut. Au-delà de 12 blocs, ou quand cela ne suffit pas, l'assistant dit de remplacer, retirer ou réduire un bloc.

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
