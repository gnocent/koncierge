# Parc des clusters

Lequel de mes clusters a besoin de moi en premier, et que faire ensuite ?

Sans aucun cluster, l'accueil montre à un super administrateur les deux portes de l'[assistant](../2-install/add-a-cluster.md) : le cluster simulé ou le sien.

## Ce que l'écran montre

![Le parc des clusters](../../assets/home-fr.png)

En haut, le verdict (le cluster à traiter, ou « Les 4 clusters vont bien »), les clusters à surveiller, les messages
produits et lus par seconde, le remplissage des disques et les brokers. La ligne **Clusters** filtre par environnement, et
la vue est **Dessin** ou **Tableau**.

- **Dessin** : le plus malade d'abord. Chaque cluster montre ses racks et brokers avec le disque de chacun, les rubans et les
  courbes de ce qui est produit et lu, ses principaux points d'attention, la part des disques et une bande de santé sur 24 h
  ou 7 j. Avec plus de clusters, les lignes deviennent des cartes, puis des tuiles par environnement.
- **Tableau** : une ligne par cluster, dix colonnes triables.

La bande de santé ne compte que les brokers, les partitions, les réplicas et les disques, pas les consumer groups : une bande
verte sous un cluster en rouge est normale. Un cluster injoignable, ou jamais joint, le dit et n'affiche aucun zéro à la
place de ses chiffres.

À droite, **Que faire ?** nomme le premier point à traiter, puis le cluster choisi (ses points, topics, partitions, consumer
groups, partitions hors broker préféré, disques, retard en résorption, heure de lecture), et les **Points d’attention** de tous
les clusters.

## Ce que tu peux faire

- Cliquer sur un cluster pour le choisir, sur son nom pour y entrer (ou **Entrer ↗** à droite).
- Chercher un cluster par son nom : le champ cherche aussi dans ses points d'attention.
- **Déclarer un cluster…** (super administrateurs), qui ouvre les [Réglages](settings.md).
- Au pied de la colonne : photo et annotation du cluster choisi, export des lignes affichées.
- Couper le **Fond maillé** dans le menu du compte.
- Interroger l'[assistant](assistant.md) : l'outil de la flotte rend la bande de santé (`levels_strip`, paramètre `span`), les
  débits (`rates`) et la topologie (`topology`).

L'accueil lit la collecte, jamais les clusters eux-mêmes.

## Raccourcis

**Ses alertes ↗** ouvre les alertes du cluster choisi ; un point d'attention ouvre l'écran qui le montre.

## Voir aussi

- [Utiliser Koncierge](README.md)
- [Alertes](operations/alerts.md)
- [Ajouter un cluster](../2-install/add-a-cluster.md)
