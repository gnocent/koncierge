# Consommation

Le menu qui montre qui lit quoi, et avec quelle réussite.

Utilise-le quand la question est « qui » : quel consumer group est en retard, quelle application lit ce topic, quel connecteur
déplace ces données.

| Écran | Il répond à | Page |
|---|---|---|
| Flux | Des producteurs aux consumer groups, combien, et qu'est-ce qui ne va pas en chemin ? | [flow.md](flow.md) |
| Consumer groups | Quels groupes sont sains, à surveiller, à traiter ? | [groups.md](groups.md) |
| Un consumer group | Où en est-il, pourquoi est-il en retard, qui sont ses membres ? | [group.md](group.md) |
| Streams | Quelles applications Kafka Streams tournent, et quelle est leur topologie ? | [streams.md](streams.md) |
| Connect | Quels connecteurs tournent, et lesquels échouent ? | [connect.md](connect.md) |

Connect n'apparaît que si le cluster déclare un cluster Kafka Connect.

## Comment lire les dessins

- **Flux** (sankey) : la largeur d'une bande est un débit, la couleur dit ce qui ne va pas. Produit à gauche, lu à droite.
- **Blocs et cartes** : la surface suit la mesure, la couleur le niveau (sain, à surveiller, à traiter, sans mesure).
- **Carte d'un groupe** : le retard d'un groupe selon sept axes (membre, machine, rack, sous-réseau, broker, topic), le plus parlant en premier.
- **Courbes** : toujours sur la période de la barre du temps.

## Voir aussi

- [Données](../data/README.md)
- [Voyage dans le temps](../time-travel.md)
- [Un consumer group prend du retard](../../5-journeys/README.md)
