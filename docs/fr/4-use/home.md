# Parc des clusters

Lequel de mes clusters a besoin de moi en premier, et que faire ensuite ?

Sans aucun cluster, l'accueil montre à un super administrateur les deux portes de l'[assistant](../2-install/add-a-cluster.md) : le cluster simulé ou le sien.

## Ce que l'écran montre

![Le parc des clusters](../../assets/home-fr.png)

En haut, le verdict (le cluster à traiter, ou « Les 4 clusters vont bien »), les clusters à surveiller, les messages
produits et lus par seconde, le remplissage des disques et les brokers. La ligne **Clusters** filtre par environnement, et
la vue est **Dessin** ou **Tableau**.

- **Dessin** : une carte par cluster, le plus malade d'abord. De haut en bas :
  - l'**anneau** : le nombre de points d'attention, découpé par gravité. À côté, combien sont à traiter (rouge), à surveiller
    (orange) et à venir (hachuré) ;
  - les **racks** : des boîtes de couleur qui contiennent leurs machines, qui contiennent leurs brokers. Un broker arrêté porte
    une croix rouge. Un disque presque plein rend son broker orange, puis rouge ;
  - les premiers sujets, autant qu'il en tient, et tous au survol ;
  - les messages produits et lus sur 24 h ou 7 j, posés sur la bande de santé, avec les deux débits du moment. Au survol de la courbe, chaque débit est dit en messages et, quand la taille des messages est connue, en octets par seconde (« ≈ », ou « ≥ » quand certains n'en ont pas, comme dans un topic compacté).
- **Tableau** : une ligne par cluster, douze colonnes triables.

La taille des cartes suit le nombre de clusters et celle de la fenêtre. Avec peu de clusters, les cartes sont grandes : chaque
broker a son numéro et la jauge de son disque. Quand elles ne tiennent plus toutes, les plus malades gardent une carte et les
autres ont une vignette, rangées par environnement ; un cluster injoignable y est en pointillé, en tête du sien.

« À traiter » compte les sujets graves, déjà là ou annoncés ; « à venir », les sujets moyens annoncés, comme un disque bientôt
plein. Chaque courbe a l'échelle de son cluster : pour comparer deux clusters, lis leurs débits, pas la hauteur des courbes.

La bande de santé ne compte que les brokers, les partitions, les réplicas et les disques, pas les consumer groups : une bande
verte sous un cluster en rouge est normale. Un cluster injoignable, ou jamais joint, le dit et n'affiche aucun zéro à la
place de ses chiffres.

À droite, sans cluster choisi, **Que faire ?** dit par quoi commencer dans tout le parc :

- **À traiter maintenant** : une ligne par cluster, avec son sujet le plus grave ;
- **À venir** : ce qui est annoncé ;
- **À surveiller** : une ligne par sujet, avec les clusters touchés. Ceux qui portent sur un objet marqué critique viennent
  d'abord, puis ceux des brokers, des partitions et des disques.

Chaque ligne mène à l'écran où agir, ou se déplie sur ses clusters. Avec un cluster choisi, la colonne ne parle que de lui : ses
premiers points, ses topics, partitions, consumer groups, brokers, racks et disques, son retard en résorption, ce qui est en
cours et l'heure de la lecture.

## Ce que tu peux faire

- Cliquer sur un cluster pour le choisir, une seconde fois ou sur son nom pour y entrer. **Échap**, un clic dans le vide ou
  **← Tout le parc** annulent le choix.
- Chercher un cluster par son nom : le champ cherche aussi dans ses points d'attention.
- **Déclarer un cluster…** (super administrateurs), qui ouvre les [Réglages](settings.md).
- Au pied de la colonne : export des clusters affichés et, avec un cluster choisi, sa photo et son annotation.
- Couper le **Fond maillé** dans le menu du compte.
- Interroger l'[assistant](assistant.md) : l'outil de la flotte rend la bande de santé (`levels_strip`, paramètre `span`), les
  débits (`rates`) et la topologie (`topology`).

L'accueil lit la collecte, jamais les clusters eux-mêmes.

## Raccourcis

**Alertes ↗**, au bas de la colonne, ouvre les alertes du cluster choisi ; un point d'attention ouvre l'écran qui le montre.

## Voir aussi

- [Utiliser Koncierge](README.md)
- [Alertes](operations/alerts.md)
- [Ajouter un cluster](../2-install/add-a-cluster.md)
