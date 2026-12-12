# Topics

The list of topics, as blocks or as a table.

## What it shows

One block per topic, same drawing rules as the families: area by size, produced rate, read rate, lag or growth; colour for the
health. Views: **Map**, **Time**, **Split**, **Table**.

The table adds what blocks cannot: last write, mean message size, partitions, replication, owner team, tags. A topic that is
usually written to and receives nothing any more is a problem ("silent topic"). A topic that no group reads is marked as having
**no reader**. The **Split** view judges whether the number of partitions fits the traffic (under-partitioned, over-partitioned,
adapted) and lists the heaviest partitions of the cluster.

## What you can do

- Filter by name, family, tag, team or state.
- Open a topic ([topic.md](topic.md)).
- **Create a topic** (a gesture with a preview), when the cluster is open to actions.

## Shortcuts

A topic opens its consumers and the consumer groups that read it; its produced and read rates open the flow.

## See also

- [A topic](topic.md)
- [Families](families.md)
- [Flow](../consumption/flow.md)
