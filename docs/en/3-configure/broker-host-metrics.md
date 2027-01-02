# Metrics of the brokers and of the hosts

This page answers: how do I read the internal metrics of brokers and machines?

A cluster can say where agents of metrics listen: the **jmx_exporter** (Prometheus format) or **Jolokia** (JSON over HTTP) in each broker's JVM, and the **node_exporter** on each machine. Koncierge reads them every minute (10 s per call, 16 agents at a time, in a loop of its own that never holds back the Kafka capture), turns counters into rates and keeps one value a minute for `retention.coarse` (3 days) and the 5-minute mean for `retention.aggregates` (15 days). Without the sections nothing is read.

```yaml
clusters:
  - id: prod
    metrics:
      source: prometheus        # or jolokia
      port: 7071                # at the host the broker announces
      # scheme: https
      # username: koncierge
      # password_file: agent.pw
      # tls: {ca_file: ca.pem}
      # brokers: {3: "kafka-c.example:7072"}
    hosts:
      port: 9100
      # names: {kafka-a: "10.0.0.1:9100"}
```

- The agent address of a broker is its announced host plus `port`, unless `brokers` gives another. `metrics.port` is required even if `brokers` names every broker.
- Machines follow the broker-to-host map (`hosts.map`, `hosts.pattern`, else the announced name). Seen from outside Docker every broker announces `localhost`: set `hosts.map`.
- Secrets are read from files only. A page over 16 MiB is refused.
- Jolokia 1.7 and 2.x are read. Rates come from counters, never from `OneMinuteRate`.
- Jolokia can also change a broker: without an access file, whoever reaches its port can. Allow reading only, from the machine of Koncierge only; [the assistant that adds a cluster](../2-install/add-a-cluster.md) gives this file and the line of the start.

## The 34 metrics of the agent

Same names whatever the agent: byte and message rates, failed and total requests, ISR changes, leader elections, idle share of request and network threads, queue size, under-replicated and offline partitions, active controller, p99 and mean latencies, JVM CPU (the share of the processors the broker may use: those of its container, quota or cpuset, else those of the whole machine) and heap, file descriptors, and, for a write, the duration of each of its steps. Koncierge works out 5 more (3 ratios, restarts, slow write): 39 per broker in the catalogue. The list with units is in the [thresholds catalogue](thresholds-catalogue.md). Some are optional: they need the rules file of Koncierge for the jmx_exporter and are named "absent" otherwise. For a machine: CPU, memory, each file system, disk and network interface (Docker, tmpfs, loop and virtual ones are left out).

## The steps of a write

Kafka times each write: queue, leader, copies, response queue, sending, and the wait imposed by a quota. They feed the **Write**
axis ([Slow writes](../4-use/physical/slow-writes.md)). With the jmx_exporter, **update the [rules file](../../../bench/collect/jmx-exporter-kafka.yml)** of Koncierge to get
them: with an old file, the total duration of a write is shown without its steps (the axis is greyed out only without an agent).

## Reading by topic

The batches per topic come from a second request of Jolokia, for 50 topics at most per broker and per reading. With the
jmx_exporter, **uncomment the per-topic lines** of the [rules file](../../../bench/collect/jmx-exporter-kafka.yml) of Koncierge: three at
the top, one rule at the end. They add three series for each topic that the broker leads. The original jmx_exporter example already
has these series, but not the duration of a write: with it alone, **Write** stays “not measured” and `slow_writes` cannot ring.

## Where it shows

The page of a broker has an *Internal metrics* section: agent state, then curves (produced and read, p99 of produce and fetch, idle time, queue, CPU, heap). The zoom on a machine shows CPU, memory, file systems, disks and network. A silent agent says since when and why.

## What is wrong

- `agent_silent`, `host_agent_silent` (warning).
- `request_threads_saturated`: threads idle under 20 % over 5 minutes (warning, severe under 10 %).
- `network_threads_saturated`: network threads idle under 20 % over 5 minutes (warning, severe under 10 %).
- `host_disk_full`: a file system over 85 % (warning, severe over 95 %). The file system of a log directory whose broker says its size is left to the problem of the broker (`disk_full`, `disk_saturation`): a disk counts once. It stays a problem of the machine if the broker does not say its size, and for every other file system (`/`, `/var`).

They go through the [alerts](alerts-and-thresholds.md). You can also write [thresholds](thresholds-catalogue.md) on any of these metrics.

## Check

`koncierge check` tries every agent: how many answer, which do not and why, and in a `partial:` line the metrics that are absent.

## Export and assistant

Values go out with the other levels, under `export.max_series` (see [observability-export](observability-export.md)). The assistant's `broker_metrics` tool gives the latest value, 15-minute mean and trend; no credential reaches it.

## Limits

A broker that is down leaves the list of agents: no `agent_silent` is raised for it. The disk is told in bytes by history and export, and as a percentage of the fullest directory by alerts: two sources, two figures.

## See also

- [Thresholds catalogue](thresholds-catalogue.md)
- [Observability export](observability-export.md)
- [Add a cluster](../2-install/add-a-cluster.md)
