# Replays

This page answers: where does the copy of a range of a topic to another stand, and what does it lose?

## What it shows

The replays **Running**, **Paused** and **Past**. At the top, where the replay stands: share copied, expected end, lost
offsets. The drawing shows what is read again, partition by partition, the replay, and the topic it is written into; the past
ones sit on their date. The **Table** view lists them.

Lost offsets are those the retention of the source erased before they were read again. Duplicates are possible on the target
after a running replay restarts; the preview names the consumer groups that will read the messages again.

## What you can do

- **Replay a topic…**: choose the range and filters, read the preview, confirm by typing the name of the target. One replay at
  a time.
- Pause, resume or cancel (what was written stays).

Replays need a cluster open to actions, and may need a second operator ([Approvals](approvals.md)). A replay to another
cluster also needs `actions.produce: true` on the target cluster (otherwise `produce_actions_disabled`). A masked source can
only go to a target covered by the same [masking](../../3-configure/masking.md) rules.

## Shortcuts

The right column opens the topic read, the topic written and the rights.

## See also

- [Messages](../data/messages.md)
- [Security and approvals](../../3-configure/security-and-approvals.md)
- [Masking](../../3-configure/masking.md)
