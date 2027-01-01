# Collection and history

Koncierge reads each cluster through a few channels, each at its own pace, and keeps what it read at a resolution that
lowers with age. Every interval below is the default; the keys sit under `clusters[].collect` and `clusters[].retention`
([full configuration](../reference/configuration.md)).

## The channels

| Channel | What is read | How | Every |
|---|---|---|---|
| Topology | brokers, topics, partitions, leaders, replicas | Kafka Admin API (Metadata) | 30 s |
| Offsets | end offsets, committed offsets, groups and members | ListOffsets, OffsetFetch, DescribeGroups | 15 s |
| Commit stream | every commit and rebalance, exactly when it happens | reads `__consumer_offsets` | continuous |
| Blocked groups | whether what follows their position is only an aborted transaction | reads the messages, keeps none | 15 s, when a group seems blocked |
| Configurations | topic and broker settings | DescribeConfigs | 30 s to 10 min, by size |
| Disks | log dirs, size of each replica | DescribeLogDirs | 30 s to 2 min, by size |
| ACLs | access rules | Admin API | as configurations |
| Broker metrics | 34 JVM measures (requests, ISR, disk, network…) | JMX exporter or Jolokia agent | 1 min |
| Host metrics | CPU, memory, disks, network of each machine | node_exporter | 1 min |
| Schema registry | subjects, versions, compatibility | its REST API | 1 min |
| Kafka Connect | connectors, tasks, states | its REST API | 30 s |
| Certificates | expiry of the certificates served and of the configured files | TLS probe, files | 1 h |

- The commit stream is on by default on a real cluster (`collect.consumer_offsets`). Without the Read right on
  `__consumer_offsets`, Koncierge falls back on the 15 s captures, retries every 5 minutes, and `koncierge check` says so.
- Configurations and disks step back with size: `collect.config_interval` and `collect.logdir_interval` fix them by hand.
  Between two full reads, only new or recently changed topics are read again ([scale](scale.md)).
- A denied ACL read is retried every 10 minutes. Quotas and SCRAM accounts are read when a screen asks, kept 30 s.
- The agents, the registry and Connect are optional blocks (`metrics:`, `registry:`, `connect:`): without them nothing
  is read and the screens say so. An agent that stops answering raises a problem.
- Alerts are evaluated every 30 s on what was collected, never on a live call to the cluster.

## What is kept, and how finely

| Age of the data | Resolution | Kept by default | Key |
|---|---|---|---|
| Last hours | one point per cycle (15 s) | 3 h | `retention.fine` |
| Last days | one point per minute | 72 h | `retention.coarse` |
| Last weeks | one point per 5 minutes, per topic, group, broker and host | 15 days | `retention.aggregates` |
| Topology and configurations | every change, with its date | 15 days | `retention.topology` |
| Events journal | each event, with its details | 180 days | `retention.events` |

- A coarser point sums up its slot according to the measure. For topics and groups it is the last value of the slot.
  For the agents of brokers and hosts, it is the mean of the rates (bytes, messages and requests per second, network
  and disk of a host), the lowest value of the free threads, and the highest of all the rest (lag, queues, p99,
  counts of partitions, processor, memory, disk space). The points of 5 minutes kept before this change stay means.
- Broker and host metrics start at the minute: kept 72 h at 1 minute, then 15 days at 5 minutes.
- Events about a single partition (leader changed, ISR shrunk…) live as long as the topology; the others are archived
  before their week is deleted and kept for `retention.events`.
- Rules checked at start: aggregates and topology keep at least 15 days; fine, coarse and aggregates never outlive the
  topology; the journal never keeps less than the topology.

## On disk

- One folder per cluster, one SQLite file per ISO week. A week past the retention is deleted whole, then the space is
  compacted two hours later.
- `meta.db` holds the settings and rules edited in the interface; `marks.db` holds the archived journal.
- Measures are written in blocks every 5 minutes, classed by time; the purge runs every hour.
- What this costs in memory, disk and CPU: [footprint](footprint.md).

See also: [how it works](how-it-works.md), [scale](scale.md), [backup and restore](../2-install/backup-restore.md).
