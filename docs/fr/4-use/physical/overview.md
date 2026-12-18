# Racks et brokers

Le premier écran de la Vue physique : à quoi ressemble le cluster maintenant, et ce qui ne va pas.

## Ce qu'il montre

Une bande de chiffres en haut : brokers en ligne, topics, consumer groups, débits produit et lu, stockage. C'est le bandeau unique du produit : des tuiles de 150 px au moins, qui se replient sur deux rangées égales à 1280 px quand la colonne de droite est ouverte ; un clic n'importe où sur une tuile mène où mène sa flèche.

Quatre vues de la même synthèse, en bascule (icônes) :

- **Carte** : une colonne par rack, une boîte par machine, une carte par broker. Une carte montre le disque, le CPU et la RAM en
  demi-cadrans, puis des barres pour les réplicas (leaders, followers, hors ISR), le produit et le lu. Un sélecteur de
  **Calque** (Débit, Disque, Leaders, Réplication, Requêtes) règle ce que les barres soulignent ; un calque sans chiffre est
  grisé. Un broker très au-dessus de la moyenne est un « point chaud ». Au-delà de quelques dizaines de brokers, la carte
  devient dense : une ligne par machine, une cellule par broker.
- **Flux** : les débits dessinés en flux, des producteurs (par famille) aux brokers par rack, puis aux lecteurs (consumer
  groups), avec le trafic de réplication de chaque rack ; Débit et Réplication sont ses deux choix.
- **Évolution** : une grille, une ligne par broker, sur la période ; choisissez la **Mesure** (Réplicas, Leaders, Disque,
  Croissance, Produit, Lu, CPU, RAM). Une cellule est le pic de son pas, colorée par rapport à la médiane des brokers.
- **Tableau** : une ligne par broker : rack, machine, état, disque, entrée, sortie, leaders, courbe.

Un lien **Écarts ↗** près des bascules ouvre l'écran des Écarts ([gaps.md](gaps.md)).

À côté du dessin, le panneau **Détail** dit « Rien de grave » ou combien de points sont à surveiller, compte ce qui est hors
ligne, sous-répliqué ou sous `min.insync.replicas`, puis liste les **Éléments à risque**, groupés par cause (un rack, une
machine ou un broker perdu, un disque qui se remplit, des consumer groups en retard, des topics sans lecteur...). Chacun a
« Que faire ? », « Juste avant » et « Photo ». Un cluster lu de façon incomplète le dit, et les aperçus qui dépendent d'une
lecture complète sont refusés tant qu'elle ne l'est pas.

## Ce que vous pouvez en faire

- Ouvrir un rack, une machine ou un broker ([zoom.md](zoom.md)).
- Demander ce qui se passe si ce rack, cet hôte ou ce broker tombe (« Si ça tombe », ou **Simuler une perte** dans la barre
  d'actions) : la perte est simulée sur la carte, rien n'est envoyé à Kafka.
- Utiliser **Juste avant** sur un élément à risque pour voir les minutes qui précèdent.
- Lancer **Rééquilibrer** ou **Leaders** depuis la barre d'actions, ou relire et exporter la carte en JSON.
- Ouvrir les réassignations ([reassignments.md](reassignments.md)) depuis un problème qui appelle un déplacement.

## Raccourcis

Un broker mène à sa page (réplicas, santé, redémarrages) ; une machine à ses brokers et à sa santé ; les chiffres de la bande
mènent à Données, Consommation et au flux ; un élément à risque aux topics et aux groupes qu'il touche.

## Voir aussi

- [Rack, machine et broker](zoom.md)
- [Réassignations](reassignments.md)
- [Alertes](../operations/alerts.md)
