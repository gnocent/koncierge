# A topic

The page of one topic: six panes.

## Panes

- **Summary**: size, partitions, replication, rates, last write and producers by partition, and the problems of the topic
  (a message dated in the future that holds back the purge, a split that does not fit).
- **Messages**: the log strip (production by partition over time; choose a group in "Read by" to see its position) and the
  reading of the topic, see [messages.md](messages.md). Actions: Produce a message, Replay, Copy, Purge.
- **Partitions**: three views, **Placement** (where each partition's copies sit, by rack and machine), **Balance** (evenness of
  size, replicas, leaders, rates) and **Table** (one row per partition, with offsets, rate, size, last write).
- **Consumers**: the groups that read the topic, as a **Flow** (producers, topic, groups) or a **Table**.
- **Configuration**: four views, **Configuration** (settings with the origin of each value, the effective retention),
  **Schemas** (only with a registry), **Access** (who may do what on it) and **Masking**.
- **Activity**: **Timeline** of what happened, **Curves** (produced rate, size), **History** (chronology of the leader and the
  ISR) and **Changes**.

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
