# Réassignations

Là où l'on déplace des réplicas, et où l'on suit les déplacements en cours.

## Ce qu'elles montrent

- **Travaux** : chaque déplacement, vidage ou rééquilibrage en frise (ou en tableau), avec son état : en cours, en pause,
  fin en cours, annulation en cours, terminé, annulé.
- **Un travail** : une fois terminé, un bilan qui met le prévu de l'aperçu face à ce qui s'est passé (un écart de 10 % ou plus est marqué) ; une
  vue **D'où vers où** (un flux de réplicas des brokers qu'ils quittent vers ceux qu'ils rejoignent ; la copie est servie par
  le leader de la partition) ou une liste ; le cluster en **carte** ou en **tableau par broker**, avant et après.

## Ce que vous pouvez faire

La barre d'actions offre **Rééquilibrer…**, **Vider un broker…**, **Déplacer des partitions…**, **Changer le facteur de
réplication…** et **Élire les leaders…**. La frise des travaux suit la barre de date ; le travail ouvert, ses gestes et les chiffres restent au présent.
Quand aucune ne tourne, l'écran dit « Aucune réassignation en cours » et montre ses chiffres vides (en cours, partitions
restantes, octets restants, débit réel, fin estimée, plafond réglé).

Sur un cluster ouvert aux actions, un opérateur dit en trois étapes ce qui part, d'où, puis vers où.

1. **Ce qui part** : les partitions d'un topic (toutes, ou choisies en blocs, ou tapées comme `0-5, 9`), ou toutes les copies d'un broker.
2. **D'où** : les brokers dont on les retire, parmi ceux qui les portent.
3. **Vers où** : tous les brokers au départ ; restreignez.

Le même écran prépare : un changement de facteur de réplication, l'élection des leaders préférés, le vidage d'un broker, un
rééquilibrage du cluster, et l'**annulation** d'un travail terminé (son aperçu est relu sur l'état présent).

Un rééquilibrage égalise les critères que vous activez et ordonnez, chacun avec sa tolérance : disque, réplicas, débit
produit, débit lu, leaders. Deux plafonds (CPU et réseau de l'hôte) tiennent les copies à l'écart d'un broker chargé, quand
les métriques d'hôte sont disponibles.

L'aperçu dit, par broker, ce qui arrive et ce qui part (réplicas, leaders, disque avant et après), les octets à copier et un
temps minimum. Rien n'est écrit avant la confirmation ; vider un broker et rééquilibrer demandent de retaper le nom. Un
travail en cours peut être mis en pause, repris ou annulé.

Règles que Koncierge tient : les réplicas restent aussi répartis entre racks et hôtes que Kafka les placerait, et un plan qui
pousserait un disque au-delà de 90 % est refusé. Un plan gardé pour exécution ou approbation est retrouvé par son empreinte pendant 24 h, même après d'autres aperçus. Le plan plus large qui dit ce que gagnerait une tolérance plus souple est calculé une fois par demande pendant 2 min. Le niveleur a un budget de calcul : un plan qu'il coupe dit « budget de calcul atteint », à part du plafond de partitions. Le débit d'un move ne se change qu'en cours ou en pause.

## Raccourcis

Un travail ouvre les topics et les brokers qu'il touche. Un déplacement en pause est un problème sur l'accueil du cluster.

## Voir aussi

- [Racks et brokers](overview.md)
- [Comparer deux dates](compare.md)
- [Opérations en cours](../operations/operations.md)
