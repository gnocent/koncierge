# Streams

Les applications Kafka Streams d'un cluster, déduites des groupes et du nom de leurs topics internes.

## Ce que l'écran montre

Vues : **Cartes** et **Liste**, triées par état puis retard, filtrées par confiance, application ou topic. Un cluster qui n'en
a aucune le dit. Une application est un groupe dont le nom préfixe un topic `-changelog` ou `-repartition`, ou qui déclare
l'assignor `stream` ; la confiance est *certaine* ou *probable*.

Une application s'ouvre en trois volets : **Résumé** (la topologie lue de gauche à droite : topics lus, sous-topologie,
repartition, stores, avec un trait plein pour ce qui est prouvé et pointillé pour ce qui est supposé), **Membres** (avec leur
présence sur 7 jours) et **Santé et Activité** (des contrôles, la vie des topics internes sur 15 jours, et ce qui se passe si
une instance redémarre sans son disque local).

La page liste ce qu'on ne peut pas voir : les nœuds sans état, les stores sans journalisation, les topics écrits quand aucun producteur n'est attribué, le minimum de sous-topologies.

## Ce que tu peux faire

Rien n'écrit : Koncierge ne démarre, ne change ni n'arrête une application, et n'envoie aucune autre requête à Kafka.

## Raccourcis

Une application ouvre son groupe, ses topics internes et les changelogs de ses stores.

## Voir aussi

- [Consumer groups](groups.md)
- [Un consumer group](group.md)
- [Flux](flow.md)
