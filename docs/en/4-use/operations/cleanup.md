# Cleanup

This page answers: which topics and consumer groups no longer serve, and how far can that be trusted?

## What the reading returns

The reading lists the topics and the consumer groups that probably no longer serve, the largest disk first, with the totals by
reason (count, partitions, bytes). It comes from the collection alone: nothing is asked of the cluster. Ask for it with
`GET /api/v1/clusters/{id}/cleanup?idle_days=30` or with the MCP tool `cleanup_candidates` ([MCP tools](../../reference/mcp-tools.md)).

## The screen

![The Cleanup screen: a map of the topics sized by their disk, those that no longer serve hatched and checked, and the selection with what it would give back](../../../assets/cleanup.png)

Open it from Operations › Cleanup. Four tiles give the reclaimable size, the topics, the partitions and the consumer groups that probably no longer serve.
Choose the delay without a sign of life: 7, 30 or 90 days. Three views show the same candidates:

- The map: one tile per topic, sized by its disk, with the groups in their own section.
- The timeline: one bar per candidate, from its last sign of life to the reading, against the mark of the delay. Topics come first, groups in a section below.
- The table: one line per candidate, sortable, with a link to the sheet of the object.

Each candidate carries its reason, as listed below. Three cases are said plainly:

- "Nothing to clean": no candidate at this delay. That is good news, not an error.
- "History too short": Koncierge has watched for less than the delay, so it judges nothing it cannot date. Pick a shorter delay or wait.
- "Not judged": the groups, when a coordinator did not answer. No group is declared idle on an incomplete reading.

## Preparing a deletion

Check objects on the map, the timeline or the table: the Selection column lists them with their size. "Prepare the deletion" files one approval request per checked object.
Nothing is deleted until an approver validates it ([Approvals](approvals.md)). On a cluster that asks for no approval, the screen refuses and sends you to the sheet of the object.
What the screen shows is a hint to check with the owner, not a certainty.

## The reasons

Only the topics of the users are judged, never the internal ones.

- `never_written`: no message was ever written, and the topic has been known for `idle_days` or more. Example: a topic created for a project that never started.
- `empty`: messages were written, none is kept, and the last write is `idle_days` old or more. Example: a topic whose retention erased everything.
- `idle`: the last write is `idle_days` old or more, with messages still kept. Example: a nightly batch that stopped a quarter ago.
- `no_reader`: written within the delay, but read by no consumer group. Example: a topic that a team stopped consuming last week.
- `no_members`: a consumer group with no member, and neither member nor commit for `idle_days` or more. A group with members is never listed, whatever its lag.

`idle_days` is 30 by default, from 1 to 365. A candidate gives its reason, the date of its last sign, its partitions and its size.

## What is never proposed

- A topic whose last write is not known: it is not guessed.
- A topic that is compacted, or whose configuration could not be read: its last values stay for good, so its last write says nothing about its use.
- Any group when the reading of the groups is incomplete (a coordinator did not answer), and a group that is not described.
- A topic too recent to be called never written: one created less than `idle_days` ago has had no time to be written.
- A topic whose size is partial: it is listed, with its size marked unknown, and left out of the byte totals.
- Anything judged at the current time: the judgment is made at the time of the last collection (`context.collected_at`), not at the time of the call.

## Limits

- A reader that uses no consumer group (manual assignment, MirrorMaker without a group, a one-off tool) is invisible. `no_reader` is therefore a hint, not a proof: confirm it with the owner before any deletion.
- What can be stated is bounded by the history observed. `context.observed_days` says for how long Koncierge has watched; when that is shorter than `idle_days`, a topic or a group not seen active is left out, and a candidate without a date says `since_at_least_days` instead.
- A batch, an archive or a topic kept for replay can be quiet for good reasons. A candidate is a question for its owner, not an order.

## See also

- [Replays](replays.md)
- [Alerts](alerts.md)
- [MCP tools](../../reference/mcp-tools.md)
