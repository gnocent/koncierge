# Voyager dans le temps

Cette page répond à : comment regarder le cluster tel qu'il était, et comparer deux moments ?

## La barre du temps

Au bas de chaque écran de cluster, la barre du temps montre une fenêtre de 1 heure à 15 jours. Chaque tranche prend la couleur
de la pire santé du cluster vue pendant cette tranche ; de petites barres comptent les événements (rouges quand certains sont
graves) ; une tranche vide n'a pas d'historique, une tranche hachurée est un trou. On la déplie ou la replie avec sa bascule.

- Glissez, ou cliquez, pour choisir la date : « État affiché : » donne la date en vigueur.
- Choisissez la fenêtre (1h, 6h, 24h, 7j, 15j) ; elle règle aussi les colonnes des cartes de chaleur et des courbes.
- La lecture rejoue vite les 30 minutes avant la date, ou autour d'un problème choisi ; pause, reprise, arrêt.
- Un rail liste les annotations et les changements déclarés de la période.

## La date dans l'adresse

La date est dans l'adresse (`at=`) avec la fenêtre (`win=`) : copiez le lien et un collègue voit le même moment. Les liens
entre écrans la gardent.

## Écrans qui ignorent la date

Alertes, Rejeux, Approbations, Réassignations et Messages lisent le présent ; le Journal liste toutes les actions ; Comparer a
ses deux dates propres. Sécurité est toujours lue maintenant. La barre le dit.

## Comparer deux dates

[Comparer deux dates](physical/compare.md) met « Avant » et « Après » côte à côte (préréglages : il y a une heure, la veille,
maintenant, ou une date libre) : brokers partis, réplicas déplacés, leaders changés, partitions et groupes changés.

## Voir aussi

- [Événements](operations/events.md)
- [Utiliser Koncierge](README.md)
- [Broker en panne](../5-journeys/broker-down.md)
