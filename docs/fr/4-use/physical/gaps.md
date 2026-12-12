# Écarts

Quel broker se distingue de ses pairs.

## Ce qu'ils montrent

Une bande d'indicateurs en haut (produit, lu, disque, leaders, réglages qui diffèrent, versions en service), puis les **Écarts
entre les brokers**, en **Barres** ou en **Tableau**. Choisissez la **Mesure** (Réplicas, Leaders, Disque, Produit, Lu, CPU,
RAM), groupez **Par** broker ou rack, et **Tri** par écart ou par nombre. Chaque broker montre sa valeur et son écart à la
moyenne (bande claire ± 25 %, orange dès 25 %, rouge dès 50 %). Les données s'exportent en CSV ou en JSON.

En dessous :

- **Configurations qui diffèrent** : sur les clés suivies, une grille des brokers pour chaque clé dont la valeur n'est pas la
  même partout, avec la valeur majoritaire ; les autres clés sont comptées comme identiques.
- **Versions mélangées** : les brokers qui ne font pas tourner la même version, ou « même version partout ».

La synthèse y renvoie par son lien **Écarts ↗** ([overview.md](overview.md)).

## Comment lire

Un broker loin des autres n'est pas une panne en soi : un broker ajouté la semaine dernière est censé être plus léger. Un écart
qui grandit, ou un réglage qui diffère sur un seul broker, voilà ce qu'il faut regarder.

## Ce que vous pouvez faire

Ouvrir le broker en écart, puis les réassignations pour égaliser la charge ([reassignments.md](reassignments.md)). Rien ici
n'écrit dans Kafka.

## Raccourcis

Un broker (↗) ouvre sa page, et le volet Réglages montre sa configuration face à ses pairs.

## Voir aussi

- [Versions](versions.md)
- [Réassignations](reassignments.md)
- [Rack, machine et broker](zoom.md)
