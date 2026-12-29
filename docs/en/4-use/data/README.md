# Data

The menu that shows what Kafka stores: families of topics, topics, messages and schemas.

Use it when the question is "what": what exists, how big, how fast, who writes, what a message contains.

| Screen | It answers | Page |
|---|---|---|
| Families | How are the topics grouped, and which family weighs, grows or falls behind? | [families.md](families.md) |
| Topics | Which topics need attention, and which ones weigh? | [topics.md](topics.md) |
| Small batches | Which messages leave one by one, and how to set Logstash? | [small-batches.md](small-batches.md) |
| A topic | What does this topic hold, who reads it, how is it set? | [topic.md](topic.md) |
| Messages | What do the messages of a topic say? | [messages.md](messages.md) |
| Schemas | What changed in the schemas, and who can no longer read what? | [schemas.md](schemas.md) |

The Schemas screen shows only when the cluster declares a Schema Registry.

## How to read the drawings

- The **area** of a block follows the chosen measure (size, rate, lag…); its colour says how things are going.
- **Time** places the items on a time axis.
- **Table** gives the same data in sortable rows.

## See also

- [Consumption](../consumption/README.md)
- [Message masking](../../3-configure/masking.md)
- [Schema Registry](../../3-configure/schema-registry.md)
