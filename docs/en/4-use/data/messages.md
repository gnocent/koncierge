# Messages

Read the contents of a topic.

## What it shows

The Messages screen of a cluster, and the Messages pane of a topic, read one partition or all of them. Pick a mode: **The last ones**
(the last N, shared among the partitions), **From a date**, **Around an offset** (one partition), **From an offset**, or
**Live** (10 minutes at most). The **Read** and **Produce** buttons, under **Mode**, sit on top. Opening reads nothing: the Read button is the only gesture that
asks Kafka for messages, and each mode tells its cost before it runs.

Three views, switched without reading again: **List** (JSON), **Table** (columns drawn from the decoded fields, the most frequent
first; groups of fields fold into one column) and **Raw** (the bytes as Kafka gave them). Raw is greyed when a masking rule aims
at the topic. A strip of the log shows the partitions and lets you click a position.

The live tail allows 32 streams in all and 4 per person (with no authentication, everybody shares the limit of 4); beyond, the answer is 429. The rights of an open stream are checked again every 30 seconds. The raw download of a message is never cached (`Cache-Control: private, no-store`).

Messages are decoded by the Schema Registry (Avro, Protobuf, JSON Schema) and go through the masking rules.

## What you can do

- Filter as blocks on the key, the value, a header or a decoded field (AND, and one OR group).
- Stop a running reading and keep what it found; go on from where it stopped.
- **Export the result** as CSV or JSON (one audit entry). Two exports run at a time at most: the third gets 429. An export cut by the server's stop answers 503.
- Analyse the keys and **Save this reading**; replay a range onto a topic of the same or another cluster.
- Produce messages, encoded by a schema if you choose one. Closed by default; the preview shows the encoded bytes and the
  target partition.

Reading contents is reserved to operators by default, and every reading goes to the audit trail. A page weighs 8 MiB at most.

## See also

- [A topic](topic.md)
- [Masking](../../3-configure/masking.md)
- [Replays](../operations/replays.md)
