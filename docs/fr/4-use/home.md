# Parc des clusters

Cette page répond à : lequel de mes clusters a besoin de moi en premier, et que faire ensuite ?

## Ce qu'elle montre

Un bloc par cluster, le plus malade d'abord. En haut, des indicateurs : le nombre de clusters, ceux où tout va bien, et les
problèmes par poids (élevés, moyens, faibles, à venir, non joints). Chaque bloc donne l'environnement, les problèmes du
cluster, ses brokers, ses topics et ses partitions, ce qui est produit et lu, le stockage et son remplissage, et l'état de
Connect et du registre (« non configuré » quand aucun n'est déclaré). **Entrer →** ouvre le cluster.

Vues : **Blocs**, **Compacte** et **Tableau**. Tri : **Le plus malade d'abord**, **Environnement**, **Nom**, **Activité**. Les
**Filtres** restreignent la flotte ; une recherche trouve un cluster ou un objet en problème.

## Prochaines actions

Une liste des actions qui comptent sur tous les clusters, chacune avec son cluster, son poids et un lien vers l'écran qui la
montre. **Tout afficher** déplie la liste entière. « Que faire ? » explique comment la lire.

## Ce que vous pouvez faire

- Ouvrir un cluster depuis son bloc, ou une action depuis la liste.
- **Déclarer un cluster…** (super administrateurs) : cela ouvre les [Réglages](settings.md).
- Choisir un cluster dans le menu de l'en-tête à tout moment.

L'accueil lit la collecte, jamais les clusters eux-mêmes.

## Voir aussi

- [Utiliser Koncierge](README.md)
- [Alertes](operations/alerts.md)
- [Ajouter un cluster](../2-install/add-a-cluster.md)
