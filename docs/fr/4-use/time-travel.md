# Voyager dans le temps

Comment regarder le cluster tel qu'il était, et comparer deux moments ?

## La frise du temps

Au bas de chaque écran de cluster, une pastille dit la date affichée et la fenêtre (**Maintenant** · 24 h), à côté d'une
petite bande de santé. Un clic déplie la frise, Échap la replie. Chaque tranche prend la couleur de la pire santé du cluster
vue pendant cette tranche ; de petites barres comptent les événements (rouges quand certains sont graves) ; une tranche vide
n'a pas d'historique, une tranche hachurée n'a pas pu être lue.

- Glisse, ou clique, pour choisir la date : **État affiché :** donne la date en vigueur. **Maintenant** revient au direct.
- Choisis la fenêtre (1 h, 6 h, 24 h, 7 j, 15 j), ou saisis une date.
- **Lire** rejoue vite les 30 minutes avant la date, ou les 15 minutes de part et d'autre d'un problème choisi.
- Un rail liste les annotations et les changements déclarés de la période.

## La date dans l'adresse

La date est dans l'adresse (`at=`) avec la fenêtre (`win=`) : copie le lien et un collègue voit le même moment. Les liens
entre écrans la gardent.

## Comparer

**Comparer à**, au pied, dit à quoi les courbes à l'écran sont comparées. Sur un écran lu en entier face à une date plus
ancienne, il propose une heure, un jour, une semaine avant, ou **Autre date**.
[Comparer deux dates](physical/compare.md) met « Avant » et « Après » côte à côte.

## Écrans qui ignorent la date

Alertes (sauf l'Historique), Journal en Tableau, Comparer deux dates (qui a les siennes), Réassignations, Rejeux,
Messages, Approbations, Ménage, Contrôles, Sécurité et Schémas. La frise est alors grisée et dit pourquoi.

## Voir aussi

- [Événements](operations/events.md)
- [Utiliser Koncierge](README.md)
- [Broker en panne](../5-journeys/broker-down.md)
