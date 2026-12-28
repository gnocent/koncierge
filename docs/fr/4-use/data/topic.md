# Un topic

La page d'un topic : sept onglets. Elle s'ouvre sur **Activité**.

## Ce que l'écran montre

- **Activité** : une ligne d'identité, cinq tuiles (Charge, Entrant et sortant, Retard, Taille, Équilibre) et le fil, un axe de
  temps partagé avec quatre couloirs : **Flux** (débit produit, débit lu en miroir, retard entre les deux, débit habituel),
  **Lecteurs** (une ligne par consumer group), **Partitions** et **Réservoir** (la taille face à la rétention).
- **Description** : qui écrit et qui lit, où sont les réplicas et les leaders, six réglages essentiels, l'équipe, le schéma et la
  fiche du catalogue.
- **Messages** : le lecteur et la production, voir [messages.md](messages.md).
- **Partitions** : **Partitions par** **Taille**, **Débit**, **Lecture** ou **Retard**, en **Dessin** (copies et leaders par rack
  et broker) ou en **Tableau**.
- **Consommateurs** : les consumer groups qui lisent le topic, en **Flux** ou en **Tableau**.
- **Configuration** : combien de temps les messages sont gardés, et ce qui a été réglé : **Réglages** (en **Dessin** ou en
  **Tableau**), **Schémas** (avec un registre), **Accès** et **Masquage**.
- **Historique** : ce qui lui est arrivé sur un même temps (messages écrits et lus, taille, leaders et ISR, lecteurs et brokers),
  en **Dessin** ou en **Tableau**, avec une ligne par partition si tu la demandes. Les réglages, leaders, partitions, alertes et
  annotations se montrent ou se cachent.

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
