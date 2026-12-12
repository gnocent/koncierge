# Streams

The Kafka Streams applications of a cluster, deduced from the groups and the names of their internal topics.

## What it shows

Views: **Cards** and **List**, sorted by state then lag, filtered by confidence, application or topic. A cluster with none says
so. An application is a group whose name prefixes a `-changelog` or `-repartition` topic, or that declares the `stream`
assignor; the confidence is *certain* or *probable*.

An application opens in three panes: **Summary** (the topology read left to right: topics read, sub-topology, repartition,
stores, with a solid line for what is proved and a dotted one for what is supposed), **Members** (with their presence over 7
days) and **Health and Activity** (checks, the life of the internal topics over 15 days, and what happens if an instance
restarts without its local disk).

The page lists what cannot be seen: stateless nodes, stores with logging off, the topics written when no producer is attributed, the minimum of sub-topologies.

## What you can do

Nothing writes: Koncierge neither starts, changes nor stops an application, and sends Kafka no further request.

## Shortcuts

An application opens its group, its internal topics and its stores' changelogs.

## See also

- [Consumer groups](groups.md)
- [A consumer group](group.md)
- [Flow](flow.md)
