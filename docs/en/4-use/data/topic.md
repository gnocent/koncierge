# A topic

The page of a topic: seven tabs. It opens on **Activity**.

## What it shows

- **Activity**: an identity line, five tiles (Load, In and out, Lag, Size, Balance) and the thread, one shared time axis with four
  lanes: **Flow** (produced rate, read rate mirrored, lag between them, usual rate), **Readers** (one line per consumer group),
  **Partitions** and **Reservoir** (size against retention).
- **Description**: who writes and who reads, where the replicas and leaders sit, six essential settings, the team, the schema and
  the catalogue card.
- **Messages**: the reader and production, see [messages.md](messages.md).
- **Partitions**: **Partitions by** **Size**, **Rate**, **Reading** or **Lag**, as a **Drawing** (copies and leaders by rack and
  broker) or a **Table**.
- **Consumers**: the consumer groups reading the topic, as a **Flow** or a **Table**.
- **Configuration**: how long messages are kept, and what was set: **Settings** (as a **Drawing** or a **Table**), **Schemas**
  (with a registry), **Access** and **Masking**.
- **History**: what happened to it over one time axis (messages written and read, size, leaders and ISR, readers and brokers), as
  a **Drawing** or a **Table**, with one line per partition if you ask for it. Settings, leaders, partitions, alerts and
  annotations can be shown or hidden.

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
