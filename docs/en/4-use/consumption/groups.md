# Consumer groups

The list of the groups of a cluster.

## What it shows

Four views: **Blocks** (one block per group, area by lag or rate), **Time** (lag in time), **Topology** (groups and the
topics they read, with sub-networks) and **Table**. A filter holds thousands of groups. The list covers the four types of groups
(classic, consumer, share, streams).

Each group carries one level, computed by the server: Healthy, To watch, To handle or No measure. The cause is told beside it, in
the colour of the level: caught by retention, stuck, stopped, hot partition, slow, idle. A group stopped or blocked with a lag is
To watch; it is To handle when the retention threatens its messages, or when an active group is more than 5 minutes behind. A group
nobody reads that has not moved for days is set aside from the colours, but stays listed. Legend: up to date, to watch (behind or
stopped with lag), to handle (far behind or caught by retention).

A trend says whether the lag grows or falls against the production: "stable" is between 95 and 105 % of it.

## What you can do

Filter by state, trend, topic, name or team; open a group ([group.md](group.md)).

## Shortcuts

A group opens the topics it reads; a topic opens the groups that read it.

## See also

- [A consumer group](group.md)
- [Flow](flow.md)
- [Streams](streams.md)
