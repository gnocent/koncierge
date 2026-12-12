# Topics

La liste des topics, en blocs ou en tableau.

## Ce qu'ils montrent

Un bloc par topic, mêmes règles de dessin que les familles : surface selon la taille, le débit produit, le débit lu, le retard
ou la croissance ; couleur pour la santé. Vues : **Carte**, **Temps**, **Découpage**, **Tableau**.

Le tableau ajoute ce que les blocs ne peuvent pas porter : dernière écriture, taille moyenne des messages, partitions,
réplication, équipe propriétaire, étiquettes. Un topic habituellement écrit qui ne reçoit plus rien est un problème (« topic
silencieux »). Un topic qu'aucun groupe ne lit est marqué **Sans lecteur**. La vue **Découpage** juge si le nombre de
partitions convient au trafic (sous-partitionné, sur-partitionné, adapté) et liste les partitions les plus lourdes du cluster.

## Ce que vous pouvez faire

- Filtrer par nom, famille, étiquette, équipe ou état.
- Ouvrir un topic ([topic.md](topic.md)).
- **Créer un topic** (un geste avec aperçu), quand le cluster est ouvert aux actions.

## Raccourcis

Un topic ouvre ses consommateurs et les consumer groups qui le lisent ; ses débits produit et lu ouvrent le flux.

## Voir aussi

- [Un topic](topic.md)
- [Familles](families.md)
- [Flux](../consumption/flow.md)
