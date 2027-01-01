# How it works

This page answers: what runs when Koncierge runs, and where does what I see come from?

Koncierge is one binary. It holds the collector, the local store, the REST API, the web interface and the MCP access for
assistants. Nothing else has to be installed.

```mermaid
flowchart LR
    K1[Kafka cluster A] --> C
    K2[Kafka cluster B] --> C
    subgraph Koncierge
        C[Collector] --> S[(Local store)]
        S --> API[REST API]
        API --> UI[Web interface]
        S --> MCP[MCP access]
        S --> X[Export]
    end
    UI --> P[People]
    MCP --> A[Assistants]
    X --> O[Observability stack]
```

## The collector

The collector reads each cluster through the Kafka Admin API, on its own pace: the topology (brokers, topics, partitions,
configurations, log dirs) every 30 seconds by default, the offsets of the groups every 15 seconds. It can also read
`__consumer_offsets` for exact commit dates, the metadata log of the controllers, the messages after the position of a consumer group that seems blocked
([security and trust](security-and-trust.md)), and the agents of metrics that a cluster declares.
It steps back by itself when a broker slows down ([footprint](footprint.md)).

## The local store

Every reading is written to a local database (SQLite) in `data_dir`: one file per week and per cluster, plus one for
accounts, settings and the audit trail. The history is kept 15 days by default.

## The interface reads the collection, never the cluster

A screen is drawn from the store. A cluster that does not answer does not freeze a page: the screen shows the last reading and says
how old it is. Because the store keeps the past, every view has its date in its address, and the time bar replays 15 days.

## Ways in

- **Web interface**: the only client of the REST API.
- **REST API**: JSON, described in OpenAPI ([reference](../reference/rest-api.md)).
- **MCP**: a server at `/mcp` for the assistant your teams already use ([tools](../reference/mcp-tools.md)).
- **Export**: the figures and the journal pushed to your observability stack, off by default
  ([export](../3-configure/observability-export.md)).
- **`/metrics`**: how Koncierge itself is doing, in the Prometheus format.

## Gestures

A change (reset offsets, move replicas, create a topic) is never one click: a preview, a confirmation, then a trace in the journal. Writes are
closed until the configuration of a cluster opens them.

See also: [collection and history](collection.md), [what it does](what-it-does.md), [footprint](footprint.md), [first run](../2-install/first-run.md).
