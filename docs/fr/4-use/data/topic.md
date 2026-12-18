# Un topic

La page d'un topic : sept volets. Elle s'ouvre sur **Activité**.

## Volets

- **Activité** : une ligne d'identité (partitions, facteur de réplication, min ISR, rétention, dernier message, lecteurs), un
  bandeau de cinq tuiles (Charge, Entrant et sortant, Retard, Taille, Équilibre ; c'est le bandeau commun : une tuile n'est jamais colorée plus grave que le topic quand il est Sain ou À surveiller, et un clic n'importe où sur elle mène où mène sa flèche) et le fil : un axe de temps partagé, un
  curseur qui lit tous les couloirs à la même heure, et quatre couloirs. **Flux** : le débit produit en haut, le débit lu par
  le consumer group suivi en miroir, la lentille du retard entre les deux et la bande du débit habituel à cette heure.
  **Lecteurs** : une ligne par consumer group, teintée par son retard ; cliquez une ligne pour la suivre dans le Flux ;
  au-delà de six, les lecteurs à jour se replient. **Partitions** : un tapis, une ligne par partition teintée par l'écart à
  la médiane du topic, avec les barres du débit du moment ; au-delà de 60 partitions, des bandes de quantiles.
  **Réservoir** : la taille d'une copie face à la rétention, et la limite de taille s'il y en a une.
- **Description** : qui écrit et qui lit (le flux du topic), où le topic est posé (racks, brokers, réplicas, leaders), six
  réglages essentiels avec un lien vers Configuration, l'équipe, le schéma si le cluster a un registre, et la carte du
  catalogue.
- **Messages** : la bande du log (production par partition dans le temps ; choisissez un groupe dans « Lu par » pour voir sa
  position) et la lecture du topic, voir [messages.md](messages.md). Actions : Produire un message, Rejouer, Copier, Purger.
- **Partitions** : trois vues, **Placement** (où sont les copies de chaque partition, par rack et machine), **Répartition**
  (régularité des tailles, réplicas, leaders, débits) et **Tableau** (une ligne par partition, avec offsets, débit, taille,
  dernière écriture).
- **Consommateurs** : les groupes qui lisent le topic, en **Flux** (producteurs, topic, groupes) ou en **Tableau**.
- **Configuration** : quatre vues, **Configuration** (les réglages avec l'origine de chaque valeur, la rétention effective),
  **Schémas** (seulement avec un registre), **Accès** (qui peut faire quoi dessus) et **Masquage**.
- **Historique** : **Frise** de ce qui s'est passé, **Courbes** (débit produit, taille), **Par partition** (chronologie du
  leader et de l'ISR) et **Changements**.

## Ce que vous pouvez faire

Sur un cluster ouvert aux actions, chacune avec un aperçu et une confirmation :

- Changer des réglages, ajouter des partitions, changer le facteur de réplication, supprimer le topic.
- Déplacer ses réplicas ([réassignations](../physical/reassignments.md)).
- **Purger** : supprimer les plus anciens messages avant un offset, avant une date, ou en gardant les n derniers de chaque
  partition. Le nom du topic est retapé pour confirmer. La purge refuse un topic seulement compacté.
- **Copier** : un nouveau topic avec les mêmes partitions et les mêmes réglages, sans les messages.
- Produire des messages (fermé par défaut), et aligner les groupes qui le lisent.

## Voir aussi

- [Messages](messages.md)
- [Topics](topics.md)
- [Groupes](../consumption/groups.md)
