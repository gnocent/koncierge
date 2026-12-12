# Un topic

La page d'un topic : six volets.

## Volets

- **Résumé** : taille, partitions, réplication, débits, dernière écriture et producteurs par partition, et les problèmes du
  topic (un message daté du futur qui retient la purge, un découpage qui ne convient pas).
- **Messages** : la bande du log (production par partition dans le temps ; choisissez un groupe dans « Lu par » pour voir sa
  position) et la lecture du topic, voir [messages.md](messages.md). Actions : Produire un message, Rejouer, Copier, Purger.
- **Partitions** : trois vues, **Placement** (où sont les copies de chaque partition, par rack et machine), **Répartition**
  (régularité des tailles, réplicas, leaders, débits) et **Tableau** (une ligne par partition, avec offsets, débit, taille,
  dernière écriture).
- **Consommateurs** : les groupes qui lisent le topic, en **Flux** (producteurs, topic, groupes) ou en **Tableau**.
- **Configuration** : quatre vues, **Configuration** (les réglages avec l'origine de chaque valeur, la rétention effective),
  **Schémas** (seulement avec un registre), **Accès** (qui peut faire quoi dessus) et **Masquage**.
- **Activité** : **Frise** de ce qui s'est passé, **Courbes** (débit produit, taille), **Historique** (chronologie du leader et
  de l'ISR) et **Changements**.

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
