# Connect

The connectors of the declared Kafka Connect clusters: which ones are not running, and why.

## What it shows

A verdict and the figures (running tasks, unread messages, workers), then the connectors as a **Drawing** (where the data comes
from, the connector and its tasks, where it goes, seven days of failures) or a **Table**. "Failed, by" **Connector** or
**Worker** changes the axis.

A connector opens on four tabs:

- **Activity** (the first one): its failures **Over the period**, task by task, with the actions and the unread messages of its
  consumer group; or their **Recurrence** over 13 weeks.
- **Summary**: the tasks, the likely causes of a failure, the lag.
- **Flow**: who feeds it and who waits for its data (see below).
- **Configuration**: the settings, secrets masked.

These are problems: a failed connector or task, a Connect that does not answer, a sink filling its dead letter queue, tasks
without an assignment, a worker that serves nothing.

### The flow of a connector

The **Drawing** goes from left to right. For a sink: who writes, the topics with what each reader has read, the other consumer
groups, then the external system. For a source: where it reads from, the connector, the topics it writes, who reads them. The
thickness of the ribbons is the rate; blue for what is produced, violet for what is read, red for a lag, red stripes for what is
produced and not read, grey hatching for what is not known.

Pick a topic or a reader: the right column gives its figures (unread, oldest, the date from which messages are lost) and leads to
its page; Escape goes back to what was told at first. The **Table** has one line per topic and per reader.

Estimated: what goes on outside Kafka (from what is written to it or read from it), the size of the unread messages (from the
mean size of a message) and the date of loss (from the retention; a size limit may bring it forward).

## What you can do

When the cluster is open to actions, each with a preview: **Create a connector**, **Restart N failures…** and **Bulk
gestures…** from the list; on a connector **Restart**, **Pause** (then **Resume**), **Stop**, **Change**, **Positions** and
**Delete**. A task has its own restart, and the configuration can be copied.

## Shortcuts

A connector opens its page, its consumer group and its topics; their pages name their connectors in turn.

## See also

- [Consumer groups](groups.md)
- [Kafka Connect](../../3-configure/kafka-connect.md)
- [Topics](../data/topics.md)
