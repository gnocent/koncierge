# Événements

Cette page répond à : que s'est-il passé sur le cluster, et dans quel ordre ?

## Ce que l'écran montre

En haut, le fait principal de la période (un broker arrêté, une alerte), les alertes à la suite, les partitions touchées et le
temps pas collecté.

Le **Dessin** est une frise : les alertes, les événements (brokers, partitions, consumer groups, topics, accès, schémas), les
opérations et les gestes, sur la même échelle. Le moment du fait est agrandi, et un trait « suit la cause » relie ce qui en
découle. Un tronçon hachuré n'a pas été collecté : c'est un manque, pas un calme. Le **Tableau** liste les mêmes faits.

**Que faire ?** dit par où chercher, par exemple quand aucun geste ni aucune opération déclarée n'explique un arrêt.

## Ce que tu peux faire

- Chercher un objet ou un compte, filtrer par gravité sous le dessin.
- Cliquer sur une marque : la colonne de droite décrit le fait.
- **Déclarer une opération** ou **Élire les leaders préférés**.
- Au pied de la colonne : photo, annotation, export.

## Raccourcis

Selon le fait choisi : **Ouvrir le broker**, **Juste avant**, **Comparer avant et après**
([Comparer deux dates](../physical/compare.md)), **Ses alertes**.

## Voir aussi

- [Voyage dans le temps](../time-travel.md)
- [Alertes](alerts.md)
- [Un broker est tombé](../../5-journeys/broker-down.md)
