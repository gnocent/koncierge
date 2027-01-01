# Messages

What does a topic hold, and what is wrong in it?

## What it shows

The Messages screen of a cluster and the Messages tab of a topic are the same reader, with **Read**, **Produce**, **Analyse the
keys**, **Saved readings** and the journal of readings. The request is composed as a sentence: what (the latest, **From a date**,
**Around an offset**, **Live**), from which topic, on which partitions (all, one, or for instance `5,8-15`), with which
condition.

Nothing is read before the **Read** button, and the cost is shown before it runs. The list has columns of your choice, and the
right column details the chosen message, down to its **Bytes**. Messages are decoded with the Schema Registry (Avro, Protobuf,
JSON Schema) and go through the masking rules.

## What you can do

- Filter on the key, the value, a header or a decoded field (AND, and one OR group).
- Stop a reading and keep what it found; resume where it stopped.
- Search the messages on screen, and sort them by date or size.
- **Export** the selection, the page or the whole reading, as CSV or JSON (an audit entry). Two exports at once at most: the third
  gets 429. An export cut by the server stopping answers 503.
- Analyse the keys, save the reading, replay a range to a topic of the same cluster or another one.

Reading the content is reserved to operators by default, and each reading goes to the audit trail. A page weighs 8 MiB at most.
Live stops after 10 minutes; it allows 32 streams in all and 4 per person (without authentication, everyone shares the limit of
4), beyond that the answer is 429. The rights of an open stream are checked again every 30 seconds. The raw download of a
message is never cached (`Cache-Control: private, no-store`).

## Produce

Closed by default, and reserved to operators: 100 messages at most, 1 MiB in all, to the partition of the key or a chosen one.
Each message is typed as text, or field by field when a schema is chosen; **Paste JSON** and **Start from a message read** fill
it. The drawing shows the partitions targeted and the consumer groups that will read them.

Three steps: **Entry**, **Preview**, **Writing**. **Preview** shows the encoded bytes and the partition of each message; only that
can be written, and any change to the entry removes it. On a cluster with dual approval, writing becomes an approval request. The **API call** of the preview hides the keys, the values and the header values (only their byte count stays); **Show the content** displays them, and **Copy** always keeps the whole call.

Once written, each message says its offset, its refusal, or that it got no answer (Kafka may have written it: read the end of the
partition before sending it again). **Take the refused again** never takes the unanswered messages.

## Shortcuts

A topic opens its messages; a message leads to its readers and its schema.

## See also

- [A topic](topic.md)
- [Masking](../../3-configure/masking.md)
- [Replays](../operations/replays.md)
