# Un topic

La page d'un topic : sept onglets. Elle s'ouvre sur **Activité**.

## Ce que l'écran montre

- **Activité** : en haut, le verdict, le débit produit et lu, l'écart entre partitions et la place gagnée ou perdue. Dessous, cinq
  bandes sur le même temps : **Flux** (produit au-dessus, lu en dessous, et son habitude), ses partitions, ce que lit chaque
  consumer group, son retard, et **Ce qu'il garde**.
- **Description** : qui écrit et avec quel schéma, sur quels brokers sont les leaders et les copies, rack par rack, et qui lit ; en
  haut, les copies, la durée de garde, la place, la taille d'un message et l'équipe.
- **Messages** : le lecteur et la production, voir [messages.md](messages.md).
- **Partitions** : **Partitions par** **Taille**, **Débit**, **Lecture** ou **Retard**, en **Dessin** (copies et leaders par rack
  et broker) ou en **Tableau**.
- **Consommateurs** : les consumer groups qui lisent le topic, en **Dessin** ou en **Tableau**.
- **Configuration** : combien de temps les messages sont gardés, et ce qui a été réglé : **Réglages** (en **Dessin** ou en
  **Tableau**), **Schémas** (avec un registre), **Accès** et **Masquage**.
- **Historique** : ce qui lui est arrivé sur un même temps (messages écrits et lus, taille, leaders et ISR, lecteurs et brokers),
  en **Dessin** ou en **Tableau**, avec une ligne par partition si tu la demandes. Les réglages, leaders, partitions, alertes et
  annotations se montrent ou se cachent.

Sur tous les onglets, la colonne de droite dit **Que faire ?**. Quand un broker freine les écritures, elle le nomme et compte les
partitions du topic qui y ont une copie ou, si aucun n'est désigné, celles qui sont écrites sur des brokers lents : voir [Écritures lentes](../physical/slow-writes.md).

## Ce que tu peux faire

Sur un cluster ouvert aux actions, chacune avec un aperçu et une confirmation ; chaque onglet propose les siennes en haut :

- Changer des réglages, ajouter des partitions, changer la réplication, rendre ou déplacer les leaders, supprimer le topic.
- Réassigner ses réplicas ([réassignations](../physical/reassignments.md)).
- **Purger** les plus anciens messages : avant un offset, avant une date, ou en gardant les n derniers de chaque partition. Le nom
  du topic est retapé. La purge refuse un topic seulement compacté.
- **Copier** : un nouveau topic avec les mêmes partitions et réglages, sans les messages.
- **Produire un message** (fermé par défaut), **Rejouer**, et aligner les consumer groups qui le lisent.

## Raccourcis

La colonne de droite mène d'une partition à ses messages, ses courbes et son broker.

## Voir aussi

- [Messages](messages.md)
- [Topics](topics.md)
- [Consumer groups](../consumption/groups.md)
