# Vue physique

Le menu qui montre le cluster comme des machines : racks, hôtes, brokers, leurs réplicas et leurs disques.

Utilisez-le quand la question est « où » : où est le problème, que toucherait une perte, qu'est-ce qui diffère entre les brokers.

| Écran | Il répond à | Page |
|---|---|---|
| Racks et brokers | Où est chaque chose, et comment va chaque broker ? | [overview.md](overview.md) |
| Rack, machine et broker | Que contient cet endroit précis et comment se comporte-t-il ? | [zoom.md](zoom.md) |
| Réassignations | Quels réplicas bougent, d'où vers où, et où en est-on ? | [reassignments.md](reassignments.md) |
| Versions | Quelle version et quelles features fait tourner chaque broker ? | [versions.md](versions.md) |
| Écarts | Quel broker se distingue de ses pairs ? | [gaps.md](gaps.md) |
| Comparer deux dates | Qu'est-ce qui a changé entre deux moments ? | [compare.md](compare.md) |

## Comment lire les dessins

- La couleur d'un bloc est son niveau : sain, à surveiller (sous-répliqué), à traiter (hors ligne ou sous `min.insync.replicas`), sans mesure (gris, hachuré).
  Une couleur ne porte jamais un chiffre à elle seule : le chiffre est toujours écrit ou dans l'infobulle.
- Le rack est le `broker.rack` des brokers : une zone de disponibilité, un datacenter ou un rack physique.
- Plusieurs brokers sur un même hôte sont une disposition courante : la machine est une boîte, les brokers sont des cartes dedans.

## Voir aussi

- [Voyager dans le temps](../time-travel.md)
- [Déplacer des réplicas en sécurité](reassignments.md)
- [Métriques des brokers et des hôtes](../../3-configure/broker-host-metrics.md)
