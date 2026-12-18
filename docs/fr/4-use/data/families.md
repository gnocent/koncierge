# Familles

Comment les topics d'un cluster sont groupés par nom, et quels groupes comptent.

## Ce qu'elles montrent

Une **famille** est un ensemble de topics qui partagent le début de leur nom. L'écran dessine un bloc par famille : la surface
suit la mesure choisie dans « Surface selon » (taille, débit produit, débit lu, retard, croissance), la couleur dit le niveau
(sain, à surveiller si sous-répliquée, à traiter si hors ligne ou sous `min.insync.replicas`, sans mesure). La surface en taille compte les partitions à une date
passée : les octets ne sont connus qu'en direct.

Une bande en haut compte ce qui est **Produit** et ce qui est **Lu**, additionnés par famille (un topic lu par deux groupes
compte deux fois), la famille la plus active, les familles à un seul topic, les topics **sans lecteur**, et les partitions
sous-répliquées.

Vues : **Carte**, **Temps** (avec la mesure de croissance) et **Tableau**.

## Ce que vous pouvez faire

- Cliquer une famille : ses topics apparaissent dans le panneau de droite ; « Retirer la famille » lève le filtre.
- Filtrer par nom ; parcourir le tableau page par page.
- Ouvrir les topics d'une famille ([topics.md](topics.md)).

## Raccourcis

Une famille mène à ses topics, aux consumer groups qui les lisent, et au flux filtré sur elle.

## Voir aussi

- [Topics](topics.md)
- [Flux](../consumption/flow.md)
- [Équipes](../organization/teams.md)
