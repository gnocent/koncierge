# Événements

Cette page répond à : qu'est-ce qui s'est passé sur le cluster, dans quel ordre ?

## Ce que l'écran montre

Les événements de la période lue, jusqu'à 15 jours : brokers, consumer groups, topics, droits, alertes, configuration et
leaders, une ligne par capture et par type. Indicateurs : événements, graves, à surveiller, objets touchés, prévenus, trous.

Deux vues : **Frise** (une rangée par objet sur la période, des marques dont la taille dit combien d'événements elles
résument) et **Liste**.

## Comment lire

- Un tronçon hachuré est un trou : le journal des métadonnées n'y a rien vu. C'est un manque, pas un calme.
- Un trait pointillé est un repère (premier incident, réassignation) ; les annotations sont listées sous la frise.
- Clique sur une marque : sa fiche s'ouvre à droite avec l'objet, l'avant et l'après, et qui a été prévenu
  (« personne : information seule » quand aucune règle n'a tiré).

Un conseil sous le titre : commence par le plus ancien événement grave, puis lis ce qui le suit.

## Ce que tu peux faire

- Filtrer par gravité, genre ou objet ; chercher un objet par son nom.
- Depuis une fiche : **Voir l’objet**, ou **Comparer avant et après** (cela ouvre [Comparer deux dates](../physical/compare.md)).
- **Annoter le cluster**, pour qu'une note apparaisse sur la frise.
- Exporter le journal tel que l'écran le montre.

Une alerte, ou la trace d'un croisement, ouvre cet écran sur l'heure autour du fait.

## Voir aussi

- [Voyage dans le temps](../time-travel.md)
- [Alertes](alerts.md)
- [Un broker est tombé](../../5-journeys/broker-down.md)
