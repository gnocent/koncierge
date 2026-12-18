# Consumer groups

La liste des groupes d'un cluster.

## Ce que l'écran montre

Quatre vues : **Blocs** (un bloc par groupe, surface selon le retard ou le débit), **Temps** (le retard en temps),
**Topologie** (les groupes et les topics qu'ils lisent, avec des sous-réseaux) et **Tableau**. Un filtre tient des milliers de
groupes. La liste couvre les quatre types de groupes (classic, consumer, share, streams).

Chaque groupe porte un niveau, calculé par le serveur : Sain, À surveiller, À traiter ou Sans mesure. La cause est dite à côté,
dans la couleur du niveau : rattrapé par la rétention, bloqué, arrêté, partition chaude, lent, inactif. Un groupe arrêté ou bloqué
avec du retard est À surveiller ; il est À traiter quand la rétention menace ses messages, ou quand un groupe actif a plus de
5 min de retard. Un groupe que personne ne lit et qui n'a pas bougé depuis des jours est mis à part des couleurs, mais reste
listé. Légende : à jour, à surveiller (en retard ou arrêté avec du retard), à traiter (très en retard ou rattrapé par la
rétention).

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
