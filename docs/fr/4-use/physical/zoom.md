# Rack, machine et broker

Les pages qui s'ouvrent quand on zoome sur un endroit de la carte.

## Rack et machine

Une page de **rack** montre ses machines et ses brokers avec les mêmes cartes et les mêmes calques que la carte. Une page de
**machine** a deux volets : **Carte** (ses brokers) et **Santé** (ses systèmes de fichiers, CPU, mémoire, disques et réseau,
quand les agents d'hôte sont déclarés). Un rack ou une machine qui n'existe pas à la date choisie le dit.

## Broker

Sept volets, et une barre d'actions (**Prêt à redémarrer ?**, **Simuler la perte du broker**, **Retirer ses leaders…**,
**Déplacer ses réplicas**, **Vider ce broker**, Photo, Annoter). La page s'ouvre sur **Activité**.

- **Activité** : le broker dans le temps, sur un seul axe, de la fenêtre choisie à maintenant. En tête, son identité (rack,
  machine, version, leaders et suiveurs) et cinq indicateurs : la charge de sa machine, ce qui est écrit et lu, les réplicas
  hors ISR, le disque, et son équilibre face aux autres brokers. Dessous, quatre couloirs : **Flux** (ce que les producteurs
  écrivent au-dessus de l'axe, ce que les consommateurs lisent en dessous, la réplication en hachures ; le ruban s'ouvre sur
  ses topics), **Ressources** (CPU, mémoire, réseau, file de requêtes, avec les seuils là où le serveur juge la mesure),
  **Son rack** (une ligne par broker du rack, pour voir qui porte quoi) et **Réservoir** (le disque, sa pente et la date où
  il serait plein). Un broker arrêté le dit, et la période d'arrêt est hachurée. Sans agent d'hôte, ce qui n'est pas mesuré
  est dit « non mesuré », jamais zéro.
- **Description** : ce qu'est le broker. **Où il se trouve** (son rack, sa machine, ses voisins), **Ce qu'il porte** (ses
  topics, la surface suit la taille sur disque, la teinte la part de leaders), ses **Disques** (un répertoire de logs par
  ligne), ses **Réglages essentiels** (version, listeners, threads, limite de réplication, marqués quand ils diffèrent des
  autres brokers). Dessous, deux blocs repliés, qu'un clic sur leur titre ouvre : **Ce qui passe par le broker** (ce qui
  entre, ce qui sort, par famille et par consumer group) et son **Identité** détaillée. Enfin, des liens vers ses autres
  volets.
- **Réplicas** : une tuile par topic qu'il héberge, en quatre vues (**Maintenant**, **Comparer**, **Dans le temps**,
  **Classement**) ; la couleur suit le Rôle, le Disque, la Croissance 24 h ou le Produit.
- **Santé** : le processus du broker (CPU, mémoire, purgé par seconde, retard des partitions menées), des indicateurs
  (Disque, Débit, Saturation, Réplication), puis des courbes (disque, réplicas, leaders...),
  chacune comparable à une heure plus tôt, à hier ou à la semaine précédente, avec la bande habituelle. Là où le serveur juge
  la mesure, la courbe trace ses seuils. La courbe du disque dit *Plein dans N jours* d'après la tendance des 7 derniers
  jours, et *Pas assez de recul* sous 24 heures de mesures.
- **Redémarrages** : l'étude « Prêt à redémarrer ? » pour le broker, sa machine ou son rack (une partition passe-t-elle hors
  ligne, le quorum garde-t-il sa majorité), les trois étapes d'un redémarrage, ses arrêts et redémarrages sur 24 h, et l'impact.
- **Réglages** : sa configuration, avec l'écart à ses pairs (voir [gaps.md](gaps.md)).
- **Historique** : les repères de ce qui s'est passé à proximité dans le temps, sur cet objet ou ses voisins.

## Ce que vous pouvez faire

- Retirer ses leaders, redémarrer, les lui rendre : les étapes guidées d'un redémarrage, chacune un geste avec aperçu.
- Déplacer ses réplicas ou le vider : voir [reassignments.md](reassignments.md).
- Simuler sa perte, et voir les consumer groups qu'elle toucherait (**Flux d'impact**, ou **Liste des consumer groups**).

## Raccourcis

Chaque topic du broker s'ouvre dans Données ; chaque consumer group touché s'ouvre dans Consommation.

## Voir aussi

- [Racks et brokers](overview.md)
- [Réassignations](reassignments.md)
- [Métriques des brokers et des hôtes](../../3-configure/broker-host-metrics.md)
