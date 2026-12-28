# Consommation

Le menu qui montre qui lit quoi, et avec quelle réussite.

Utilise-le quand la question est « qui » : quel consumer group est en retard, quelle application lit ce topic, quel connecteur
déplace ces données.

| Écran | Il répond à | Page |
|---|---|---|
| Flux | Des producteurs aux consumer groups, combien, et qu'est-ce qui ne va pas en chemin ? | [flow.md](flow.md) |
| Consumer groups | Quels consumer groups sont en retard, et qu'ont-ils en commun ? | [groups.md](groups.md) |
| Un consumer group | Que lui est-il arrivé, où est son retard, qui sont ses membres ? | [group.md](group.md) |
| Streams | Quelle application Kafka Streams demande une action, et pourquoi ? | [streams.md](streams.md) |
| Connect | Quels connecteurs ne tournent pas, et pourquoi ? | [connect.md](connect.md) |

Connect n'apparaît que si le cluster déclare un cluster Kafka Connect.

## Comment lire les dessins

- **Flux** : la largeur d'un ruban est un débit, sa couleur le retard. Ce qui produit est à gauche, ce qui lit à droite.
- **Retard d'un consumer group** : réparti selon sept axes (machine, membre, rack client, broker, rack du broker, sous-réseau,
  topic) ; il s'ouvre sur le premier qui explique le retard.
- **Couleur du retard** : du vert (à jour) au rouge (2 h de retard et plus).
- **Temps** : les dessins datés suivent la période de la frise, au pied de l'écran.

## Voir aussi

- [Données](../data/README.md)
- [Voyage dans le temps](../time-travel.md)
- [Parcours par situation](../../5-journeys/README.md)
