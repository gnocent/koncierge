# Versions

Où en est la montée de version, et qui peut être arrêté maintenant.

## Ce que l'écran montre

Le verdict et les chiffres en haut, puis deux formes :

- **Dessin** : les brokers par machine et par rack, chacun avec sa version, la version finalisée du cluster et les versions
  possibles ensuite. Pendant une montée, il la montre dans le temps, propose le broker suivant et les autres copies de ses
  partitions, et dit ce que finaliser ouvrirait.
- **Tableau** : un broker par ligne, et les niveaux finalisés des fonctions.

Deux versions parmi les brokers : normal pendant une montée, à regarder quand cela dure.

## Ce que tu peux faire

- Déclarer une montée, depuis la barre d'actions.
- Cliquer sur un broker : sa version, depuis quand, ses arrêts, ses partitions et ses leaders.
- Copier la commande de finalisation, à lancer toi-même sur un broker.
- Exporter. L'écran n'écrit rien dans Kafka.

## Raccourcis

Le broker choisi mène à sa page, à ses redémarrages, à ses réglages et au retrait de ses leaders.

## Voir aussi

- [Écarts](gaps.md)
- [Racks et brokers](overview.md)
- [Référence de configuration](../../reference/configuration.md)
