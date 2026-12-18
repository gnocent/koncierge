# Export to observability

This page answers: how do I push metrics and events to an OTLP endpoint or to Elasticsearch?

Two kinds of target, usable together: an OTLP/HTTP endpoint (such as an OpenTelemetry collector) and Elasticsearch, written straight with `_bulk`. Off by default: without an `export:` section nothing starts and nothing connects. Koncierge pushes and never reads back. The section is in the settings and applies at restart.

```yaml
export:
  interval: 1m                     # 15 s at least
  otlp:
    url: https://otel-collector.example:4318
  elastic:
    urls: [https://es1.example:9200, https://es2.example:9200]
    api_key_file: elastic-api-key.txt
```

Secrets come from files (`header_files`, `password_file`, `api_key_file`); `ca_file` verifies the server. A URL carries no credentials. `koncierge check` tries each target.

## What goes out

- Each period, per cluster, figures at every level down to the partition: cluster, brokers, topics, groups, a group on a topic, partitions, a group on a partition. Where [agents](broker-host-metrics.md) are declared, the metrics of brokers and machines too.
- Events, each sent once per target: the journal, the alerts (start with diagnosis, end, comment, `alert.event`), the actions and the audit trail. Names and figures go out, never message contents.

## OTLP

Metrics go to `<url>/v1/metrics` and events, as log records, to `<url>/v1/logs`, in protobuf with gzip. Names and units follow the Kafka metrics receiver of the OpenTelemetry collector (`kafka.brokers`, `kafka.topic.partitions`, `kafka.consumer_group.lag`...), plus Koncierge's own in the same `kafka.` namespace (`kafka.broker.disk.used`, `kafka.topic.produce_rate`, `kafka.consumer_group.lag_seconds.lower`/`.upper`, `kafka.problem.open`...). A 429, 502, 503 or 504 is tried again up to five times. A 404, 405 or 415 means the `url` is not an OTLP/HTTP endpoint: shown as `rejected`, retried at every period.

## Elasticsearch

Three data streams named after `prefix` (`koncierge` by default): `koncierge-metrics`, `koncierge-lag` and `koncierge-events`. Data streams need Elasticsearch 8 or later.

- With `setup: true` (default) the first send creates lifecycle policies, index templates and streams. A policy that already exists is never modified.
- A 409 is a duplicate, not a failure. A 429 or 5xx is offered again three times.
- A key with `setup` on needs `manage_ilm` and `manage_index_templates` on the cluster, and `auto_configure`, `create_index`, `create_doc`, `view_index_metadata` and `manage` on `koncierge-*`; `monitor` on the cluster is only for `koncierge check`. Without `manage` the rollover is refused and streams never roll over.

## Events

Events leave every 10 s, with a place kept per target in the database: after a stop they resume where they stopped, as far as the sources go back. A new target gets what comes next, not the past. Elasticsearch gets each event once, OTLP at least once. What a target refuses for good is counted and given up. An event leaves as it was first written: a broker that leaves is sent at once with its exact date and `left: unknown`; the way it left (clean or abrupt), settled at the next reading, shows in Koncierge but is not sent again.

## The cap and skipped periods

Each cluster sends at most `max_series` per period (500,000 by default; a partition counts one series per replica). Levels are kept in order (cluster, brokers, broker metrics, machine metrics, topics, groups...) and the first that does not fit keeps its most important objects. The cut is never silent: counted on `/metrics` and warned in the log. A target still busy with the last period is not offered the next: the period is skipped and counted, nothing queues.

## Scraping `/metrics` with Prometheus

`/metrics` is Koncierge's own page in Prometheus format, to scrape. Without setting it is public and shows the health of the collection, the open alerts, the load, the export and the memory, per cluster by name, and nothing of what Kafka holds.

To also expose the state of Kafka, give the page a token: `server.metrics_token_file` is the path of a file that holds the token. From then on `/metrics` answers `401` without `Authorization: Bearer <token>`.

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

With the token, per cluster: `koncierge_cluster_issues{cluster,level}` (open problems at each level: severe, warn, info, upcoming), `koncierge_cluster_partitions{cluster,state}` (offline, under_replicated, under_min_isr) and `koncierge_alerts_open_by_severity{cluster,severity}` (severe, warn, info). Never per topic, partition or consumer group. While a cluster is not read (`koncierge_cluster_up` at 0), its series are absent: no old figure shows as current. The setting applies at restart.

## State

`/metrics` gives per target (label `target`): `koncierge_export_last_success_timestamp_seconds`, `koncierge_export_periods_sent_total`, `_periods_skipped_total`, `_errors_total`, `_consecutive_errors`, `koncierge_export_last_error{target,kind}`, `_series_sent_total`, `_series_dropped_total`, `_frames_unchanged_total`, the event counters (`_events_sent_total`, `_events_rejected_total`, `_events_skipped_total`, `_event_errors_total`) and the counters of each target (`_requests_total`, `_docs_total`...). Per cluster (label `cluster`): `koncierge_export_series` and `koncierge_export_series_dropped`.

## See also

- [Export](export.md)
- [Broker and host metrics](broker-host-metrics.md)
- [Journal alerts](journal-alerts.md)
