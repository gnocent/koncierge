# Families

How the topics of a cluster are grouped by name, and which groups matter.

## What it shows

A **family** is a set of topics that share the start of their name. The screen draws one block per family: the area follows the
measure chosen in "Area by" (size, produced rate, read rate, lag, growth), the colour says the level (healthy, to watch when under-replicated,
to handle when offline or under `min.insync.replicas`, no measure). The area in size counts partitions at a past date: bytes are known live only.

A band on top counts what is **Produced** and what is **Read**, added up by family (a topic read by two groups counts twice), the
busiest family, the families with a single topic, the topics with **no reader**, and the under-replicated partitions.

Views: **Map**, **Time** (with the growth measure) and **Table**.

## What you can do

- Click a family: its topics appear in the right panel; "Remove the family" lifts the filter.
- Filter by name; page through the table.
- Open the topics of a family ([topics.md](topics.md)).

## Shortcuts

A family leads to its topics, to the consumer groups that read them, and to the flow filtered on it.

## See also

- [Topics](topics.md)
- [Flow](../consumption/flow.md)
- [Teams](../organization/teams.md)
