# Rack, machine et broker

Les pages qui s'ouvrent quand on zoome sur un endroit de la carte.

## Rack et machine

Les deux s'ouvrent sur **Description** : le verdict (la part du débit du cluster, et s'il ou elle peut s'arrêter), les chiffres,
puis la carte recadrée, avec le même choix **Voir** que sur [Racks et brokers](overview.md).

- Un **rack** montre ses machines et ses brokers, avec leurs topics et leurs leaders.
- Une **machine** montre ses brokers, le disque de chacun et, quand l'agent d'hôte répond, son processeur, sa mémoire et
  ses autres points de montage.

La colonne de droite dit ce qui se passe s'il ou elle s'arrête : lisible, inscriptible, leaders à réélire, quorum, topics et
consumer groups touchés. **Simuler son arrêt** le dessine.

Le volet **Activité** montre le même endroit dans le temps. La machine a aussi un volet **Santé** : un réservoir par disque, puis
Kafka par broker, processeur et mémoire, disque et réseau sur un même axe.

## Broker

Sept volets. La barre d'actions offre **Simuler son arrêt**, **Déplacer ses réplicas** et **Vider**.

- **Description** (par défaut) : où il se trouve, ce qu'il porte, ses disques, ses réglages essentiels ; dépliables, ce qui passe
  par lui et son identité.
- **Activité** : le broker dans le temps : ce qui est écrit et lu, ses ressources, les brokers de son rack et son disque.
- **Réplicas** : ses partitions par topic, celles qu'il mène et celles qu'il suit, d'où il recopie et vers qui. **Réplicas par**
  Disque, Croissance ou Produit ; **Dessin**, **Temps** ou **Tableau**.
- **Santé** : le disque, sa place face aux autres en écritures, puis sur un même axe Kafka face à son rack, la réplication et
  l'ISR, les leaders, le processeur et la mémoire, le disque. Le choix **Écriture** montre le trajet d'une écriture et la durée de
  chaque étape, la règle du temps, puis trois bandes dans le temps (écriture, threads, lots) : voir [Écritures lentes](slow-writes.md).
- **Redémarrages** : peut-il s'arrêter maintenant, pour le broker, sa machine ou son rack (minimum de copies, quorum,
  contrôleur, autres arrêtés). Trois étapes : **Retirer** ses leaders, redémarrer Kafka à la main, **Rendre** ses leaders.
  Dessous, ses redémarrages passés.
- **Réglages** : **Ce qui diffère** des autres brokers, ou **Tout**. Un secret reste masqué.
- **Historique** : ce qui a changé sur ce broker et chez ses voisins, sous les courbes d'écriture et de lecture, de leaders, de
  copie et de disque. Une période non mesurée est hachurée.

## Raccourcis

**Zoom arrière** remonte au rack ou à la machine, **Sur la carte** revient à la carte. La colonne de droite mène aux topics et
aux consumer groups touchés.

## Voir aussi

- [Racks et brokers](overview.md)
- [Réassignations](reassignments.md)
- [Métriques des brokers et des hôtes](../../3-configure/broker-host-metrics.md)
