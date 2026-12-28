# Topics

The topics: which ones need attention, and which ones weigh?

## What the screen shows

Three views: **Drawing**, **Time**, **Table**. The axis chooses what counts: **Size**, produced rate, read rate, **Lag**,
retention or **Partitioning** (retention and partitioning are not kept in the past). In the drawing, one tile per topic,
grouped by family; beyond 60 topics, one box per family with its topics inside. The pills under the drawing filter by state; a
topic that no consumer group reads is marked as having **no reader**.

A click chooses a topic: the right column details it and leads to its page. The table adds what the drawing cannot carry (last
write, mean message size, partitions, replication, team, tags). The **Partitioning** axis judges whether the number of
partitions fits the traffic (under-partitioned, over-partitioned, concentrated) and shows the heaviest partitions.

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
