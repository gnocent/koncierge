# Vue physique

Le menu qui montre le cluster comme des machines : racks, hôtes, brokers, leurs réplicas et leurs disques.

Utilise-le quand la question est « où » : où est le problème, que toucherait une perte, qu'est-ce qui diffère entre les brokers.

| Écran | Il répond à | Page |
|---|---|---|
| Racks et brokers | Où est le travail, qui sort du lot, que perd-on si quelque chose s'arrête ? | [overview.md](overview.md) |
| Rack, machine et broker | Que porte cet endroit précis, et peut-il s'arrêter ? | [zoom.md](zoom.md) |
| Écritures lentes | Kafka freine-t-il mes écritures, et que changer ? | [slow-writes.md](slow-writes.md) |
| Réassignations | Quand sera-ce fini, et qu'est-ce qui retient ? | [reassignments.md](reassignments.md) |
| Versions | Où en est la montée de version, et qui peut être arrêté maintenant ? | [versions.md](versions.md) |
| Écarts | Quel broker ne porte pas la même chose que les autres ? | [gaps.md](gaps.md) |
| Comparer deux dates | Qu'est-ce qui a changé entre deux moments ? | [compare.md](compare.md) |

## Comment lire les dessins

- Le rack est le `broker.rack` des brokers : une zone de disponibilité, un datacenter ou un rack physique.
- Plusieurs brokers sur un même hôte sont une disposition courante : la machine est une boîte, les brokers sont des cartes dedans.

## Voir aussi

- [Voyager dans le temps](../time-travel.md)
- [Déplacer des réplicas en sécurité](reassignments.md)
- [Métriques des brokers et des hôtes](../../3-configure/broker-host-metrics.md)
