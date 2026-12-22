# Parc des clusters

Cette page répond à : lequel de mes clusters a besoin de moi en premier, et que faire ensuite ?

Sans aucun cluster, l'accueil montre à un super administrateur les deux portes de l'[assistant](../2-install/add-a-cluster.md) : le cluster simulé ou le sien.

## Ce qu'elle montre

![Le parc des clusters : le bandeau de synthèse, la santé sur 24 heures, une tuile par cluster et les points d'attention](../../assets/home-fr.png)

De haut en bas :

- **La barre** : le nombre de clusters affichés, le tri (**Le plus malade d'abord**, **Environnement**, **Nom**,
  **Activité**), les filtres d'environnement, une recherche de cluster ou d'objet en problème, et la bascule des vues.
  Elle est à la même place dans toutes les vues.
- **Le bandeau de synthèse** : l'heure de la dernière lecture, une phrase sur le parc (« tout est sous contrôle », ou
  ce qui demande une action maintenant), cinq compteurs (élevés, à venir, moyens, faibles, injoignables) et la frise de
  santé des clusters. Il est le même dans toutes les vues.
- **Les clusters**, dans la vue choisie.
- **Points d'attention**, à droite : ce qu'il y a à faire sur tous les clusters, rangé par horizon. **Maintenant** :
  les points élevés et les clusters injoignables. **Bientôt** : ce qui arrive à ce rythme (disque bientôt plein,
  certificat qui expire). **À surveiller** : les points moyens et faibles. Chaque point nomme son cluster, donne un
  raccourci vers l'écran qui le montre, et **Que faire ?** explique comment le traiter.

## Les vues

Quatre vues, à bascule ; l'adresse garde la vue (`?as=controle`…) et la période de la frise (`?span=7d`).

- **Contrôle** (par défaut) : une tuile par cluster. Un anneau compte ses points par niveau ; dessous, ses topics,
  partitions et consumer groups, les courbes de ce qui est produit et lu, le remplissage du stockage, l'état de Connect
  et du registre de schémas, et sa cause principale.
- **Topologie** : chaque tuile dessine son cluster : racks, machines, brokers, et le ruban produit → lu.
- **Compacte** : une ligne par cluster, deux par rangée, avec son état et les courbes produit et lu.
- **Table** : un tableau, avec l'environnement, les problèmes, les débits, le stockage, les brokers et la
  version de Kafka.

Un clic sur un cluster ouvre son détail à la place des points d'attention : son état, ses partitions hors ligne ou
sous-répliquées, ses opérations en cours, sa frise de santé, et **Entrer dans le cluster →**.

## La frise

Pour chaque créneau (30 minutes sur 24 heures, 3 heures sur 7 jours), la frise montre la santé du service du cluster :
élevé, moyen, faible, sain, injoignable, ou sans historique. Elle ne compte que ce qui touche le service : cluster
injoignable ou en échec, brokers, machines ou racks perdus, contrôleur perdu, partitions hors ligne ou sous le minimum
de réplicas synchronisés, réplicas hors synchronisation, disques pleins ou presque pleins, collecte ou stockage en échec. Les autres
points d'attention (exposition, rétention, consommateurs et leur retard, certificats, saturations, prévisions…) n'y figurent pas :
ils sont dans les compteurs et dans la colonne de droite. La même frise sert dans le détail du cluster.

## Ce que vous pouvez faire

- Ouvrir un cluster depuis sa tuile, ou l'écran d'un point depuis la colonne de droite.
- Ouvrir l'assistant : sur l'accueil, la colonne de droite se replie pour lui laisser la place.
- **Déclarer un cluster…** (super administrateurs) : cela ouvre les [Réglages](settings.md).
- Couper le fond maillé, figé, avec **Fond maillé** dans le menu du compte (mémorisé dans le navigateur).
- Interroger l'[assistant](assistant.md) : l'outil de la flotte rend la frise (`levels_strip`, paramètre `span`), les
  débits (`rates`) et la topologie (`topology`).

L'accueil lit la collecte, jamais les clusters eux-mêmes.

## Voir aussi

- [Utiliser Koncierge](README.md)
- [Alertes](operations/alerts.md)
- [Ajouter un cluster](../2-install/add-a-cluster.md)
