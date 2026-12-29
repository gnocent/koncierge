# Racks et brokers

Le premier écran de la Vue physique : où est le travail, qui sort du lot, et ce que l'on perdrait si quelque chose s'arrêtait.

## Ce que l'écran montre

En haut, le verdict, puis les topics, les consumer groups, ce qui est produit et lu par seconde, et le disque occupé.

**Voir** choisit ce que la carte met en avant : **Débit**, **Disque**, **Leaders**, **Charge**, **Réplication**, **Écriture** ou
**Échanges**. Trois formes :

- **Dessin** : une colonne par rack, une boîte par machine, une carte par broker, avec son débit sur la période, son disque, ses
  leaders et réplicas, son processeur et la marque du contrôleur. Un broker à deux fois ses voisins ou plus est encadré. Sous
  chaque rack : peut-il s'arrêter sans rien perdre. **Échanges** dessine les topics, les leaders par rack, les consumer groups et
  la copie d'un rack à l'autre.
- **Temps** : une courbe par broker, produit au-dessus et lu en dessous, à la même échelle. En **Écriture** : la durée d'une
  écriture au-dessus, les octets écrits en dessous, et un trait à l'heure où le ralentissement a commencé.
- **Tableau** : une ligne par broker.

Au-delà de 14 brokers, un champ filtre la carte.

**Écriture** (elle remplace **Requêtes**) répond à « Kafka freine-t-il les écritures ? » : la durée d'une écriture par broker, ses
étapes, et le broker en cause quand les mesures le désignent, relié à ceux qui l'attendent. La page
[Écritures lentes](slow-writes.md) donne le parcours, en vidéo aussi.

## Ce que tu peux faire

- Cliquer sur un broker : la colonne de droite dit ce qui se passe **S'il s'arrête**, et mène à ses réplicas, à sa santé et aux
  consumer groups exposés.
- **Simuler une perte** : la perte d'un rack, d'une machine ou d'un broker s'affiche sur la carte, avec les leaders à réélire et
  les partitions touchées. Rien n'est envoyé à Kafka. **Quitter la simulation** revient à la carte.
- **Rééquilibrer** ou **Élire les leaders** depuis la barre d'actions ([reassignments.md](reassignments.md)).

## Raccourcis

Un rack, une machine ou un broker ouvre sa page ([zoom.md](zoom.md)) ; les chiffres du haut marqués ↗ mènent à leur écran.

## Voir aussi

- [Rack, machine et broker](zoom.md)
- [Réassignations](reassignments.md)
- [Écritures lentes](slow-writes.md)
- [Alertes](../operations/alerts.md)
