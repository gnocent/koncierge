# Versions

Quelle version fait tourner chaque broker, et ce que le cluster a activé.

## Ce qu'elles montrent

Une bande compte les brokers sur la version principale, ceux encore sur une plus ancienne, depuis quand les versions sont
mélangées, et le prochain à monter. Puis trois vues, en bascule :

- **Carte des brokers** : le cluster dessiné rack par rack, chaque broker avec sa version.
- **Histoire par machine** : les versions dans le temps, machine par machine, pour qu'une mise à niveau se lise comme une suite.
- **Tableau** : un broker par ligne.

Un bloc **Version et features** liste les features finalisées du cluster en **Niveaux** (ou en tableau). Sur un cluster Kafka
4.x, la page nomme aussi l'ELR des partitions dégradées (quel broker est attendu pour qu'elles reprennent sans perte), un
broker isolé par le contrôleur, et un contrôleur dédié tombé, avec ce que cela fait au quorum.

Deux versions différentes parmi les brokers lèvent un problème de « versions mélangées » : normal pendant une mise à niveau,
à regarder quand cela dure.

## Ce que vous pouvez faire

Exporter les versions des brokers. Rien ici n'écrit dans Kafka.

## Raccourcis

Un broker ouvre sa page ; une machine ouvre son zoom.

## Voir aussi

- [Écarts](gaps.md)
- [Racks et brokers](overview.md)
- [Référence de configuration](../../reference/configuration.md)
