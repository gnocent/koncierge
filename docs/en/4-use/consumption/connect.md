# Connect

The connectors of the declared Kafka Connect clusters.

## What it shows

The connectors as **Tiles**, **By worker** or a **Table**, with tiles for the states (Failed, Paused, Running, Other states)
and the Connect clusters that answer. A connector opens in four panes: **Summary** (tasks, failures, probable causes, lag of
its group), **Flow** (a drawing and a table, with the positions), **Configuration** (secrets masked, never read back in the
clear) and **Activity** (its history over the period). A sink is linked to its group
and topics. The failures of the last 7 days are counted.

A connector or task that fails, a Connect that does not answer, a sink that fills its dead letter queue, tasks left unassigned
and a worker that serves nothing are problems.

## What you can do

When the cluster is open to actions, each with a preview of what changes in the configuration (added, changed, removed keys):
**Create a connector**, **Restart N failures…** and **Bulk gestures…** from the list; on a connector **Restart**, **Pause**
(then Resume), **Stop**, **Edit**, **Positions**, **Copy the configuration** and **Delete**; a task has its own Restart.

## Shortcuts

A connector opens its topics and its group; their pages name their connectors in turn.

## See also

- [Consumer groups](groups.md)
- [Kafka Connect](../../3-configure/kafka-connect.md)
- [Topics](../data/topics.md)
