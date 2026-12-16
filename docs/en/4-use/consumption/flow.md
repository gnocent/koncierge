# Flow

The path of the data, from the producers through the topics to the consumer groups.

## What it shows

A sankey drawing: producers (counted without a name) on the left, topics and brokers by rack in the middle, consumer groups on
the right. The width of a band is a rate; the colour is what is wrong. Every rate says its gesture: produced on the left, read on
the right. The lag of each group appears as a small curve in its node.

Two views, as toggles:

- **Logical**: the topics and the groups; the partitions of one zoomed topic appear between the topic and its groups.
- **Physical**: the groups' members and the partitions they read, by rack and broker (the nearest replica when it applies).

On a large cluster, families of topics keep the drawing readable; otherwise the 30 topics and groups that matter are drawn and the
search reaches the others. An animation follows the rate. A **List** replaces the drawing when you want rows.

## What you can do

- Click a node: the right panel shows what is produced, read, the lag, members, readers, replication, partitions and producers,
  with a curve over the period of the time bar, and the last write of a topic.
- **Zoom here** or **Filter on it** from the panel; search by name, kept in the address.
- Compare two dates: what is gone since the earlier one is listed.

## Shortcuts

A topic opens its page, a group its Activity, a broker the Physical view ("Open in Overview").

## See also

- [Consumer groups](groups.md)
- [Topics](../data/topics.md)
- [Racks and brokers](../physical/overview.md)
