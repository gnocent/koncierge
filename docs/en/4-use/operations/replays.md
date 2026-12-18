# Replays

This page answers: which replays of a range of a topic are running, paused or done, and did any lose data?

## What it shows

The replays started from a topic, with indicators: partitions finished, lost offsets. Views: **Flow** (source topics,
replays, target topics), **Progress** (by partition, for one replay) and **Table**. Filters: state, started by, target.

## How to read it

- The state line says "No replay in trouble", or counts replays paused on an error and lost offsets.
- Lost offsets are those the retention of the source took before they were read.
- A silent source means what you see dates from the last read.
- Open the sheet of a replay to read the reason of a pause. Duplicates are possible on the target after a restart
  of a running job; the preview names the groups that will read the messages again.

## What you can do

- "Replay a topic…": choose the range and filters, read the preview, confirm by typing the target name.
- Pause, resume or cancel a job (what was written stays).
- Jump to the source, the messages of the target, the journal or the consumers.

Replays need a cluster open to actions, and may need a second operator ([Approvals](approvals.md)). A replay to another cluster also needs `actions.produce: true` on the target cluster (otherwise `produce_actions_disabled`). A masked source can only go to a target covered by the same [masking](../../3-configure/masking.md) rules.

## See also

- [Messages](../data/messages.md)
- [Security and approvals](../../3-configure/security-and-approvals.md)
- [Masking](../../3-configure/masking.md)
