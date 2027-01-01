# Collecte et historique

Koncierge lit chaque cluster par quelques canaux, chacun à son rythme, et garde ce qu'il a lu à une résolution qui
baisse avec l'âge. Chaque intervalle ci-dessous est la valeur par défaut ; les clés sont sous `clusters[].collect` et
`clusters[].retention` ([configuration complète](../reference/configuration.md)).

## Les canaux

| Canal | Ce qui est lu | Comment | Tous les |
|---|---|---|---|
| Topologie | brokers, topics, partitions, leaders, réplicas | API Admin de Kafka (Metadata) | 30 s |
| Offsets | offsets de fin, offsets commités, groupes et membres | ListOffsets, OffsetFetch, DescribeGroups | 15 s |
| Flux des commits | chaque commit et chaque rééquilibrage, au moment exact | lecture de `__consumer_offsets` | en continu |
| Groupes bloqués | si ce qui suit leur position n'est qu'une transaction annulée | lecture des messages, aucun gardé | 15 s, quand un groupe semble bloqué |
| Configurations | réglages des topics et des brokers | DescribeConfigs | 30 s à 10 min, selon la taille |
| Disques | log dirs, taille de chaque réplica | DescribeLogDirs | 30 s à 2 min, selon la taille |
| ACL | règles d'accès | API Admin | comme les configurations |
| Métriques des brokers | 34 mesures de la JVM (requêtes, ISR, disque, réseau…) | agent JMX exporter ou Jolokia | 1 min |
| Métriques des hôtes | CPU, mémoire, disques, réseau de chaque machine | node_exporter | 1 min |
| Registre de schémas | subjects, versions, compatibilité | son API REST | 1 min |
| Kafka Connect | connecteurs, tâches, états | son API REST | 30 s |
| Certificats | expiration des certificats servis et des fichiers configurés | sonde TLS, fichiers | 1 h |

- Le flux des commits est actif par défaut sur un cluster réel (`collect.consumer_offsets`). Sans le droit Read sur
  `__consumer_offsets`, Koncierge se replie sur les captures de 15 s, réessaie toutes les 5 minutes, et `koncierge check`
  le signale.
- Configurations et disques s'espacent avec la taille : `collect.config_interval` et `collect.logdir_interval` les fixent
  à la main. Entre deux lectures complètes, seuls les topics nouveaux ou modifiés récemment sont relus ([échelle](scale.md)).
- Une lecture des ACL refusée est retentée toutes les 10 minutes. Quotas et comptes SCRAM sont lus quand un écran les
  demande, gardés 30 s.
- Les agents, le registre et Connect sont des blocs facultatifs (`metrics:`, `registry:`, `connect:`) : sans eux rien
  n'est lu et les écrans le disent. Un agent qui ne répond plus lève un problème.
- Les alertes sont évaluées toutes les 30 s sur ce qui a été collecté, jamais par un appel direct au cluster.

## Ce qui est gardé, et à quelle finesse

| Âge des données | Résolution | Gardé par défaut | Clé |
|---|---|---|---|
| Dernières heures | un point par cycle (15 s) | 3 h | `retention.fine` |
| Derniers jours | un point par minute | 72 h | `retention.coarse` |
| Dernières semaines | un point toutes les 5 minutes, par topic, groupe, broker et hôte | 15 jours | `retention.aggregates` |
| Topologie et configurations | chaque changement, daté | 15 jours | `retention.topology` |
| Journal des événements | chaque événement, avec son détail | 180 jours | `retention.events` |

- Un point plus grossier est la dernière valeur présente dans son créneau, pas une moyenne : un pic ne reste visible que
  dans les paliers plus fins.
- Les métriques des brokers et des hôtes commencent à la minute : 72 h à 1 minute, puis 15 jours à 5 minutes.
- Les événements d'une seule partition (leader changé, ISR réduit…) vivent aussi longtemps que la topologie ; les autres
  sont archivés avant la suppression de leur semaine et gardés `retention.events`.
- Règles vérifiées au démarrage : agrégats et topologie gardent au moins 15 jours ; fin, grossier et agrégats ne
  survivent jamais à la topologie ; le journal ne garde jamais moins que la topologie.

## Sur le disque

- Un dossier par cluster, un fichier SQLite par semaine ISO. Une semaine sortie de la rétention est supprimée entière,
  puis l'espace est compacté deux heures plus tard.
- `meta.db` garde les réglages et les règles saisis dans l'interface ; `marks.db` garde le journal archivé.
- Les mesures sont écrites par blocs toutes les 5 minutes, classées par temps ; la purge passe toutes les heures.
- Ce que cela coûte en mémoire, disque et CPU : [empreinte](footprint.md).

Voir aussi : [comment ça marche](how-it-works.md), [échelle](scale.md), [sauvegarde et restauration](../2-install/backup-restore.md).
