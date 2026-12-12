# Data

The menu that shows what Kafka stores: families of topics, topics, messages and schemas.

Use it when the question is "what": what exists, how big, how fast, who writes it, what a message holds.

| Screen | It answers | Page |
|---|---|---|
| Families | How are the topics grouped, and which group weighs, grows or lags? | [families.md](families.md) |
| Topics | Which topics exist, how big, how active, which are unread? | [topics.md](topics.md) |
| A topic | What does this topic hold, who reads it, how is it set? | [topic.md](topic.md) |
| Messages | What do the messages of a topic say? | [messages.md](messages.md) |
| Schemas | Which subjects and versions does the registry hold, and who uses them? | [schemas.md](schemas.md) |

The Schemas screen appears only when the cluster declares a Schema Registry.

## How the drawings read

- **Blocks** are treemaps: one block per item, the area follows the measure you pick ("Area by": size, produced rate, read
  rate, lag, growth), the colour says how it goes. The smallest keep a minimum size to stay visible; the rest is in the table.
- **Time** views put the items on an axis of time; the measure "Growth" draws bytes gained or lost on one symmetric scale.
- **Table** is the same data as a sorted, filterable list.

## See also

- [Consumption](../consumption/README.md)
- [Masking of messages](../../3-configure/masking.md)
- [Schema Registry](../../3-configure/schema-registry.md)
