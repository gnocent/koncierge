# Streams

The Kafka Streams applications of a cluster, inferred from the consumer groups and the names of their internal topics.

## What it shows

An application is a consumer group whose name prefixes a `-changelog` or `-repartition` topic, or that declares the `stream`
assignor; the recognition is certain or probable.

The list gives the verdict and the figures (instances, unread messages, state kept, forgotten internal topics), then the
applications as a **Drawing** (what they read, their steps and the state kept, their instances, the unread messages) or a
**Table**.

An application opens on three tabs:

- **Health and activity** (the first one): checks (copies of the state, compacted changelogs, purge, a single reader,
  instances), then the unread messages, the instances and the internal topics over time.
- **Summary**: the topics read, the steps and the state kept, what is proven and what is assumed.
- **Members**: the **Presence** of the instances, or the **State kept**.

The page says what cannot be seen, for instance stateless nodes.

## What you can do

Nothing writes: Koncierge does not start, change or stop an application. The list is filtered by application, topic or degree of
certainty.

## Shortcuts

An application opens its consumer group, its topics and the client hosts.

## See also

- [Consumer groups](groups.md)
- [A consumer group](group.md)
- [Flow](flow.md)
