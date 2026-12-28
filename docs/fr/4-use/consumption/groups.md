# Consumer groups

La liste des consumer groups d'un cluster : lesquels sont en retard, depuis quand, et ce qu'ils ont en commun.

## Ce que l'écran montre

En haut, le nombre de consumer groups en retard, puis les messages non lus et le plus ancien, la part lue de ce qui est produit,
ceux sans membre et les instables. Un consumer group est en retard quand son plus ancien message non lu attend depuis 60 s ou
plus, en rouge dès 5 min.

**Vus par** choisit l'axe :

- **Consumer group** : une ligne chacun, les pires d'abord, avec le retard, les non lus sur la période, la lecture face à la
  production et la marge avant une perte par la rétention. Quand les lignes sont basses ou nombreuses, le détail passe en bulle
  et le reste se plie en « N autres ».
- **Machine**, **Sous-réseau**, **Broker** (le leader des partitions), **Topic** : ce que les consumer groups en retard ont en
  commun.
- **Taille** : la surface suit les partitions, par famille quand ils sont nombreux.

La vue **Tableau** liste les mêmes consumer groups, avec d'autres colonnes à cocher. La liste couvre les quatre types (classic,
consumer, share, streams). L'état et sa couleur sont calculés par le serveur, comme sur la fiche.

## Ce que tu peux faire

Filtrer par nom ou par topic lu, et par le tiroir du champ : équipe, type, état, tendance, retard minimal… Cliquer sur un objet le
décrit à droite, avec ses liens. Au pied de cette colonne : photo, annotation du consumer group choisi, export.

## Raccourcis

La colonne de droite ouvre la fiche du consumer group, son retard et ses membres ([group.md](group.md)), ou le topic choisi.

## Voir aussi

- [Un consumer group](group.md)
- [Flux](flow.md)
- [Streams](streams.md)
