# Comparer deux dates

Ce qui a changé dans le cluster entre deux moments.

## Ce qu'il montre

Choisissez une date **Avant** et une date **Après**, parmi des choix rapides (il y a 1 h, 6 h, hier, 7 j ; maintenant, il y a
1 h, hier) ou une date libre. L'écran compte ce qui s'est passé entre elles : brokers partis, brokers arrivés, leaders
changés, ISR changés, partitions déplacées, topics et consumer groups changés. Trois vues :

- **Par rack** : les brokers de chaque rack, avec réplicas et leaders avant et après.
- **Déplacements** : les réplicas passés d'un broker à l'autre, en flux.
- **Partitions** : les partitions changées, une par ligne.

Si rien n'a changé, l'écran dit « Rien n'a changé entre ces dates ». Il s'ouvre depuis l'écran Événements (« Zoom arrière :
Événements »).

## Ce que vous pouvez faire

- **Lire la période** : l'écran anime ce qui a changé entre les deux dates.
- Ouvrir un broker, un topic ou un groupe qui a changé.

Les dates suivent l'heure des lectures de Koncierge ; les champs de date refusent une heure que supprime un changement d'heure.

## Raccourcis

Une partition changée ou déplacée ouvre son topic ; un broker parti ou arrivé ouvre sa page.

## Voir aussi

- [Voyager dans le temps](../time-travel.md)
- [Réassignations](reassignments.md)
- [Événements](../operations/events.md)
