# A topic

The page of one topic: seven panes. It opens on **Activity**.

## Panes

- **Activity**: an identity line (partitions, replication factor, min ISR, retention, last message, readers), a band of five
  tiles (Load, In and out, Lag, Size, Balance; the band is the common one: a tile is never coloured graver than the topic when it is Healthy or To watch, and a click anywhere on it leads where its arrow leads) and the thread: one shared time axis, a cursor that reads every lane at the
  same hour, and four lanes. **Flow**: the produced rate on top, the rate read by the followed consumer group mirrored below,
  the lens of the lag between them and the band of the usual rate at that hour. **Readers**: one line per consumer group,
  tinted by its lag; click a line to follow it in the Flow; beyond six, the readers that are up to date fold away.
  **Partitions**: a carpet, one line per partition tinted by its gap to the median of the topic, with bars of the current
  rate; beyond 60 partitions, bands of quantiles. **Reservoir**: the size of one copy against the retention, and the size
  limit if there is one.
- **Description**: who writes and who reads (the flow of the topic), where the topic sits (racks, brokers, replicas, leaders),
  six essential settings with a link to Configuration, the team, the schema if the cluster has a registry, and the card of
  the catalogue.
- **Messages**: the log strip (production by partition over time; choose a group in "Read by" to see its position) and the
  reading of the topic, see [messages.md](messages.md). Actions: Produce a message, Replay, Copy, Purge.
- **Partitions**: three views, **Placement** (where each partition's copies sit, by rack and machine), **Balance** (evenness of
  size, replicas, leaders, rates) and **Table** (one row per partition, with offsets, rate, size, last write).
- **Consumers**: the groups that read the topic, as a **Flow** (producers, topic, groups) or a **Table**.
- **Configuration**: four views, **Configuration** (settings with the origin of each value, the effective retention),
  **Schemas** (only with a registry), **Access** (who may do what on it) and **Masking**.
- **History**: **Timeline** of what happened, **Curves** (produced rate, size), **By partition** (chronology of the leader and
  the ISR) and **Changes**.

## What you can do

On a cluster open to actions, each with a preview and a confirmation:

- Change settings, add partitions, change the replication factor, delete the topic.
- Move its replicas ([reassignments](../physical/reassignments.md)).
- **Purge**: delete the oldest messages before an offset, before a date, or keeping the last n of each partition. The topic
  name is typed again to confirm. It refuses a topic that only compacts.
- **Copy**: a new topic with the same partitions and settings, without messages.
- Produce messages (closed by default), and align the groups that read it.

## See also

- [Messages](messages.md)
- [Topics](topics.md)
- [Groups](../consumption/groups.md)
