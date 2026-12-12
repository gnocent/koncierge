# Consumer groups

La liste des groupes d'un cluster.

## Ce que l'écran montre

Quatre vues : **Blocs** (un bloc par groupe, surface selon le retard ou le débit), **Temps** (le retard en temps),
**Topologie** (les groupes et les topics qu'ils lisent, avec des sous-réseaux) et **Tableau**. Un filtre tient des milliers de
groupes. La liste couvre les quatre types de groupes (classic, consumer, share, streams).

Un mot donne l'état de chaque groupe, le pire qui s'applique, avec ses preuves : rattrapé par la rétention, bloqué, arrêté,
partition chaude, lent, sain, inactif, indéterminé. Un groupe que personne ne lit et qui n'a pas bougé depuis des jours est
mis à part des couleurs, mais reste listé. Légende : à jour, en retard, arrêté ou très en retard.

Une tendance dit si le retard grandit ou baisse par rapport à la production : « stable » veut dire entre 95 et 105 % de
celle-ci.

## Ce que tu peux faire

Filtrer par état, tendance, topic, nom ou équipe ; ouvrir un groupe ([group.md](group.md)).

## Raccourcis

Un groupe ouvre les topics qu'il lit ; un topic ouvre les groupes qui le lisent.

## Voir aussi

- [Un consumer group](group.md)
- [Flux](flow.md)
- [Streams](streams.md)
