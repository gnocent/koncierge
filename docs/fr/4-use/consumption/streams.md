# Streams

Les applications Kafka Streams d'un cluster, déduites des consumer groups et du nom de leurs topics internes.

## Ce que l'écran montre

Une application est un consumer group dont le nom préfixe un topic `-changelog` ou `-repartition`, ou qui déclare l'assignor
`stream` ; la reconnaissance est certaine ou probable.

La liste donne le verdict et les chiffres (instances, messages non lus, état gardé, topics internes oubliés), puis les
applications en **Dessin** (ce qu'elles lisent, leurs étapes et l'état gardé, leurs instances, les non lus) ou en **Tableau**.

Une application s'ouvre en trois onglets :

- **Santé et activité** (le premier) : des contrôles (copies de l'état, changelogs compactés, purge, un seul lecteur,
  instances), puis les non lus, les instances et les topics internes dans le temps.
- **Résumé** : les topics lus, les étapes et l'état gardé, ce qui est prouvé et ce qui est supposé.
- **Membres** : la **Présence** des instances, ou l'**État gardé**.

La page dit ce qu'on ne peut pas voir, par exemple les nœuds sans état.

## Ce que tu peux faire

Rien n'écrit : Koncierge ne démarre, ne change ni n'arrête une application. La liste se filtre par application, topic ou
degré de certitude.

## Raccourcis

Une application ouvre son consumer group, ses topics et les machines clientes.

## Voir aussi

- [Consumer groups](groups.md)
- [Un consumer group](group.md)
- [Flux](flow.md)
