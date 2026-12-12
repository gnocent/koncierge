# Consumer groups

The list of the groups of a cluster.

## What it shows

Four views: **Blocks** (one block per group, area by lag or rate), **Time** (lag in time), **Topology** (groups and the
topics they read, with sub-networks) and **Table**. A filter holds thousands of groups. The list covers the four types of groups
(classic, consumer, share, streams).

One word gives the state of each group, the worst that applies, with its proofs: caught by retention, stuck, stopped, hot
partition, slow, healthy, idle, undetermined. A group nobody reads that has not moved for days is set aside from the colours, but
stays listed. Legend: up to date, behind, stopped or far behind.

A trend says whether the lag grows or falls against the production: "stable" is between 95 and 105 % of it.

## What you can do

Filter by state, trend, topic, name or team; open a group ([group.md](group.md)).

## Shortcuts

A group opens the topics it reads; a topic opens the groups that read it.

## See also

- [A consumer group](group.md)
- [Flow](flow.md)
- [Streams](streams.md)
