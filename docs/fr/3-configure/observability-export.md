# Export vers l'observabilité

Cette page répond à : comment pousser métriques et événements vers un point OTLP ou vers Elasticsearch ?

Deux sortes de cibles, utilisables ensemble : un point OTLP/HTTP (comme un collecteur OpenTelemetry) et Elasticsearch, écrit directement avec `_bulk`. Éteint par défaut : sans section `export:`, rien ne démarre et rien ne se connecte. Koncierge pousse et ne relit jamais. La section est dans les réglages et s'applique au redémarrage.

```yaml
export:
  interval: 1m                     # 15 s au minimum
  otlp:
    url: https://otel-collector.example:4318
  elastic:
    urls: [https://es1.example:9200, https://es2.example:9200]
    api_key_file: elastic-api-key.txt
```

Les secrets viennent de fichiers (`header_files`, `password_file`, `api_key_file`) ; `ca_file` vérifie le serveur. Une URL ne porte aucun identifiant. `koncierge check` essaie chaque cible.

## Ce qui sort

- À chaque période, par cluster, des chiffres à tous les niveaux jusqu'à la partition : cluster, brokers, topics, groupes, un groupe sur un topic, partitions, un groupe sur une partition. Là où des [agents](broker-host-metrics.md) sont déclarés, les métriques des brokers et des machines aussi.
- Des événements, chacun envoyé une fois par cible : le journal, les alertes (début avec diagnostic, fin, commentaire, `alert.event`), les actions et la piste d'audit. Les noms et les chiffres sortent, jamais le contenu des messages.

## OTLP

Les métriques vont vers `<url>/v1/metrics` et les événements, en enregistrements de log, vers `<url>/v1/logs`, en protobuf avec gzip. Les noms et les unités suivent le récepteur de métriques Kafka du collecteur OpenTelemetry (`kafka.brokers`, `kafka.topic.partitions`, `kafka.consumer_group.lag`...), plus ceux de Koncierge dans le même espace `kafka.` (`kafka.broker.disk.used`, `kafka.topic.produce_rate`, `kafka.consumer_group.lag_seconds.lower`/`.upper`, `kafka.problem.open`...). Un 429, 502, 503 ou 504 est réessayé jusqu'à cinq fois. Un 404, 405 ou 415 veut dire que l'`url` n'est pas un point OTLP/HTTP : affiché `rejected`, réessayé à chaque période.

## Elasticsearch

Trois data streams nommés d'après `prefix` (`koncierge` par défaut) : `koncierge-metrics`, `koncierge-lag` et `koncierge-events`. Les data streams demandent Elasticsearch 8 ou plus.

- Avec `setup: true` (défaut), le premier envoi crée les politiques de cycle de vie, les modèles d'index et les streams. Une politique qui existe déjà n'est jamais modifiée.
- Un 409 est un doublon, pas un échec. Un 429 ou 5xx est proposé de nouveau trois fois.
- Une clé avec `setup` actif demande `manage_ilm` et `manage_index_templates` sur le cluster, et `auto_configure`, `create_index`, `create_doc`, `view_index_metadata` et `manage` sur `koncierge-*` ; `monitor` sur le cluster ne sert qu'à `koncierge check`. Sans `manage`, le rollover est refusé et les streams ne tournent jamais.

## Événements

Les événements partent toutes les 10 s, avec une position gardée par cible en base : après un arrêt, ils reprennent où ils se sont arrêtés, aussi loin que remontent les sources. Une nouvelle cible reçoit ce qui suit, pas le passé. Elasticsearch reçoit chaque événement une fois, OTLP au moins une fois. Ce qu'une cible refuse pour de bon est compté et abandonné. Un événement part tel qu'il a été écrit la première fois : le départ d'un broker est envoyé tout de suite, à sa date exacte, avec `left: unknown` ; la façon dont il est parti (propre ou brutale), établie à la lecture suivante, se voit dans Koncierge mais n'est pas renvoyée.

## Le plafond et les périodes sautées

Chaque cluster envoie au plus `max_series` par période (500 000 par défaut ; une partition compte une série par réplica). Les niveaux sont gardés dans l'ordre (cluster, brokers, métriques de brokers, métriques de machines, topics, groupes...) et le premier qui ne tient pas garde ses objets les plus importants. La coupe n'est jamais silencieuse : comptée sur `/metrics` et signalée dans le log. Une cible encore occupée par la dernière période ne reçoit pas la suivante : la période est sautée et comptée, rien ne s'empile.

## Lire `/metrics` avec Prometheus

`/metrics` est la page propre à Koncierge, au format Prometheus, à interroger. Sans réglage, elle est publique et donne la santé de la collecte, les alertes ouvertes, la charge, l'export et la mémoire, par cluster nommé, et rien de ce que contient Kafka.

Pour exposer aussi l'état de Kafka, donnez un jeton à la page : `server.metrics_token_file` est le chemin d'un fichier qui contient le jeton. Dès lors, `/metrics` répond `401` sans `Authorization: Bearer <jeton>`.

```yaml
server:
  metrics_token_file: /run/secrets/koncierge-metrics-token
```

```yaml
# prometheus.yml
scrape_configs:
  - job_name: koncierge
    scheme: https
    bearer_token_file: /etc/prometheus/koncierge-metrics-token
    static_configs:
      - targets: ['koncierge.example:8090']
```

Avec le jeton, par cluster : `koncierge_cluster_issues{cluster,level}` (problèmes ouverts à chaque niveau : severe, warn, info, upcoming), `koncierge_cluster_partitions{cluster,state}` (offline, under_replicated, under_min_isr) et `koncierge_alerts_open_by_severity{cluster,severity}` (severe, warn, info). Jamais par topic, partition ou consumer group. Tant qu'un cluster n'est pas lu (`koncierge_cluster_up` à 0), ses séries sont absentes : aucun ancien chiffre ne passe pour actuel. Le réglage s'applique au redémarrage.

## État

`/metrics` donne par cible (étiquette `target`) : `koncierge_export_last_success_timestamp_seconds`, `koncierge_export_periods_sent_total`, `_periods_skipped_total`, `_errors_total`, `_consecutive_errors`, `koncierge_export_last_error{target,kind}`, `_series_sent_total`, `_series_dropped_total`, `_frames_unchanged_total`, les compteurs d'événements (`_events_sent_total`, `_events_rejected_total`, `_events_skipped_total`, `_event_errors_total`) et les compteurs de chaque cible (`_requests_total`, `_docs_total`...). Par cluster (étiquette `cluster`) : `koncierge_export_series` et `koncierge_export_series_dropped`.

## Voir aussi

- [Export](export.md)
- [Métriques des brokers et des hôtes](broker-host-metrics.md)
- [Alertes sur le journal](journal-alerts.md)
