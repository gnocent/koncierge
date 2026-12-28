# Familles

Comment les topics d'un cluster sont groupés par nom, et lesquels pèsent.

## Ce que l'écran montre

Une **famille** est un ensemble de topics qui partagent le début de leur nom. Un verdict et cinq chiffres (place occupée, ce qui
entre, ce qui sort, familles en retard, familles sans équipe), puis **Familles par** **Taille**, **Débit**, **Lecture** ou
**Retard**, en trois formes :

- **Dessin** : une case par famille. La surface est toujours la place sur disque (à une date passée, les partitions, les octets
  n'étant connus qu'en direct). La courbe de 24 h est celle de la mesure choisie ; la barre, les topics de la famille, en rouge ceux
  en retard ; à droite, un ruban par consumer group.
- **Temps** : une ligne par famille, les courbes de l'écran Topics, sur la période du pied de page. Au survol, le débit en octets
  suit les messages par seconde.
- **Tableau** : une ligne par famille, triable.

La **Taille** dit aussi combien de familles grossissent.

## Ce que tu peux faire

- Choisir une famille : la colonne de droite donne ses chiffres et ses consumer groups, et propose de lui donner une équipe.
- Créer un topic depuis le titre.
- Filtrer par nom, topic ou équipe, et par état avec les pastilles du pied (lu en retard, sans lecteur, sain).

## Raccourcis

Une famille mène à ses topics et à ses flux.

## Voir aussi

- [Topics](topics.md)
- [Flux](../consumption/flow.md)
- [Équipes](../organization/teams.md)
