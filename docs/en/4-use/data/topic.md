# A topic

The page of a topic: seven tabs. It opens on **Activity**.

## What it shows

- **Activity**: at the top, the verdict, the rate produced and read, the gap between partitions, and the space gained or lost.
  Below, five bands over the same time: **Flow** (produced above, read below, and its usual), its partitions, what each consumer
  group reads, its lag, and **What it keeps**.
- **Description**: who writes and with which schema, on which brokers the leaders and the copies sit, rack by rack, and who reads;
  at the top, the copies, how long messages are kept, the space, the size of a message and the team.
- **Messages**: the reader and production, see [messages.md](messages.md).
- **Partitions**: **Partitions by** **Size**, **Rate**, **Reading** or **Lag**, as a **Drawing** (copies and leaders by rack and
  broker) or a **Table**.
- **Consumers**: the consumer groups reading the topic, as a **Drawing** or a **Table**.
- **Configuration**: how long messages are kept, and what was set: **Settings** (as a **Drawing** or a **Table**), **Schemas**
  (with a registry), **Access** and **Masking**.
- **History**: what happened to it over one time axis (messages written and read, size, leaders and ISR, readers and brokers), as
  a **Drawing** or a **Table**, with one line per partition if you ask for it. Settings, leaders, partitions, alerts and
  annotations can be shown or hidden.

On every tab, the right column says **What to do?**. When a broker slows writes, it names it and counts the partitions of the
topic that have a copy there or, when none is named, those written on slow brokers: see [Slow writes](../physical/slow-writes.md).

## What you can do

On a cluster open to actions, each with a preview and a confirmation; each tab offers its own at the top:

- Change settings, add partitions, change replication, hand back or move leaders, delete the topic.
- Reassign its replicas ([reassignments](../physical/reassignments.md)).
- **Purge** the oldest messages: before an offset, before a date, or keeping the last n of each partition. The topic name is typed
  again. The purge refuses a compacted-only topic.
- **Copy**: a new topic with the same partitions and settings, without the messages.
- **Produce a message** (closed by default), **Replay**, and align the consumer groups reading it.

## Shortcuts

The right column leads from a partition to its messages, its curves and its broker.

## See also

- [Messages](messages.md)
- [Topics](topics.md)
- [Consumer groups](../consumption/groups.md)
