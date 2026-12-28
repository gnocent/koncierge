# Cleanup

This page answers: what no longer serves, and what holds it back?

## What it shows

At the top, the verdict (what can go, nothing to delete, or too early to tell), what is held, what still serves and for how many
days Koncierge has watched. You choose the delay without a sign of life: 7, 30 or 90 days.

- **Drawing**: each object in front of three gates (**Not read**, **Not written**, **Nothing needs it**), with what holds it.
- **Time**: each object since its last sign of life.
- **Table**: one line per object.

Topics, consumer groups and ACLs of deleted topics are judged.

![The Cleanup screen](../../../assets/cleanup.png)

## What you can do

Check objects: the **Selection** column lists them. **Prepare the deletion…** files one request per object, and nothing is
deleted until an approver validates it ([Approvals](approvals.md)). What the screen shows is a hint to check with the owner,
not a certainty.

## The same reading by the API

The reading comes from the collection alone: nothing is asked of the cluster. It is also given by
`GET /api/v1/clusters/{id}/cleanup?idle_days=30` or by the MCP tool `cleanup_candidates` ([MCP tools](../../reference/mcp-tools.md)).

## The reasons

Only the topics of the users are judged, never the internal ones. A topic is a candidate only when it passes three gates:
no living reader, no write within the delay, nothing that depends on it.

- `never_written`: no message was ever written, and the topic has been known for `idle_days` or more. Example: a topic created for a project that never started.
- `empty`: messages were written, none is kept, and the last write is `idle_days` old or more. Example: a topic whose retention erased everything.
- `idle`: the last write is `idle_days` old or more, with messages still kept. Example: a nightly batch that stopped a quarter ago.
- `no_reader`: written within the delay, but read by no consumer group. It is not a candidate: it is held (`held`), since it is still
  written. Example: a topic that a team stopped consuming last week.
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

- A reader that uses no consumer group (manual assignment, MirrorMaker without a group, a one-off tool) is invisible. "No reader" is therefore a hint, not a proof: confirm it with the owner before any deletion.
- What can be stated is bounded by the history observed. `context.observed_days` says for how long Koncierge has watched; when that is shorter than `idle_days`, a topic or a group not seen active is left out, and a candidate without a date says `since_at_least_days` instead.
- A batch, an archive or a topic kept for replay can be quiet for good reasons. A candidate is a question for its owner, not an order.

## See also

- [Replays](replays.md)
- [Alerts](alerts.md)
- [MCP tools](../../reference/mcp-tools.md)
