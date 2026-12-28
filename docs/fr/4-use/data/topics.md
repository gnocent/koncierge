# Topics

Les topics : lesquels sont à traiter, et lesquels pèsent ?

## Ce que montre l'écran

Trois vues : **Dessin**, **Temps**, **Tableau**. L'axe choisit ce qui compte : **Taille**, débit produit, débit lu,
**Retard**, rétention ou **Découpage** (la rétention et le découpage ne sont pas gardés dans le passé). Dans le dessin, une
tuile par topic, regroupée par famille ; au-delà de 60 topics, une boîte par famille et ses topics dedans. Les pastilles sous
le dessin filtrent par état ; un topic qu'aucun consumer group ne lit est marqué **Sans lecteur**.

Un clic choisit un topic : la colonne de droite le détaille et mène à sa fiche. Le Tableau ajoute ce que le dessin ne porte
pas (dernière écriture, taille moyenne des messages, partitions, réplication, équipe, étiquettes). L'axe **Découpage** juge si
le nombre de partitions convient au trafic (sous-partitionné, sur-partitionné, concentré) et montre les partitions les plus
lourdes.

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
