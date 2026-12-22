# Flux

Le chemin des données, des producteurs aux consumer groups en passant par les topics.

## Ce que l'écran montre

Un dessin sankey : les producteurs (comptés sans nom) à gauche, les topics et les brokers par rack au milieu, les consumer
groups à droite. La largeur d'une bande est un débit ; la couleur dit ce qui ne va pas. Chaque débit dit son geste : produit à
gauche, lu à droite. Le retard de chaque groupe apparaît en petite courbe dans son nœud.

Deux vues, à bascule :

- **Logique** : les topics et les groupes ; les partitions d'un topic zoomé apparaissent entre le topic et ses groupes.
- **Physique** : les membres des groupes et les partitions qu'ils lisent, par rack et par broker (le réplica le plus proche
  quand il s'applique).

Sur un gros cluster, des familles de topics gardent le dessin lisible ; sinon on dessine les 30 topics et groupes qui comptent
et la recherche atteint les autres. Une animation suit le débit. Une **Liste** remplace le dessin quand tu veux des lignes.

## Ce que tu peux faire

- Clique sur un nœud : le panneau de droite montre ce qui est produit, lu, le retard, les membres, les lecteurs, la
  réplication, les partitions et les producteurs, avec une courbe sur la période de la barre du temps, et la dernière
  écriture d'un topic.
- **Zoomer ici** ou **Filtrer sur lui** depuis le panneau ; recherche par nom, conservée dans l'adresse.
- **Filtres** : en plus des filtres usuels, **Topics sans lecteur** garde les topics qu'aucun groupe ne lit, et **Nature du groupe** garde les groupes Applications, Connect ou Streams. Une option à 0 est grisée.
- Compare deux dates : ce qui a disparu depuis la plus ancienne est listé.

## Raccourcis

Un topic ouvre sa page, un groupe son Activité, un broker la vue Physique (« Ouvrir dans Vue d’ensemble »).

## Voir aussi

- [Consumer groups](groups.md)
- [Topics](../data/topics.md)
- [Racks et brokers](../physical/overview.md)
