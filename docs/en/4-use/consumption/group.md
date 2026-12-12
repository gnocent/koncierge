# A consumer group

The page of one group; the reading of one topic by the group opens under it.

## Panes

- **Summary**: the flow of the group, its state word and verdicts (a partition blocked since a date, a hot partition holding
  more than half of the lag).
- **Lag**: the lag by topic, on one absolute scale: **Map** (by partition, grouped by topic), **Time**, **Retention** (a
  group the retention is catching up with is flagged before it loses messages), **Curves**, **Heatmap**, **Table**.
- **Members**: **Balance** (the share each member carries against the fair share), **Map**, **Machines**, **Time**, **Table**.
  Groups that assign their own partitions are recognized, and judged by their positions.
- **Settings**: "Who has access" (the ACLs that touch the group, as Kafka computes them), the alert rules that watch it
  with a link to create one, and a link to the saved positions.
- **Activity**: commits (Bars or Table), rebalances (Ribbon) and events; the exact dates come from the internal offsets topic when Koncierge
  may read it, otherwise from the captures, and the screen says which.

## Two quantities, never mixed

The **age of the oldest unread** is bounded by what was observed; the upper bound stays open ("over...") rather than wrong. The
**estimated catch-up** is the time to read what waits while the topic goes on being written.

## What you can do

From the action bar, each with a preview per partition: **Reset** (to the start or end of the log, an offset, a date, relative),
**Align** (on another position, such as the oldest or newest one of the groups that read the topic), **Prepare a new consumer
group** (empty and already positioned like this one, at the start, the end, a date or an imported plan; this group is not
touched), **Clean** (keep one reading group per topic), **Delete the offsets** and **Delete the consumer group**. **Photo** and
**Annotate** are there too. On the page of a group reading one topic (click the topic) you also find **Transfer reading**, which
copies the positions to a stopped group, and **Purge up to its position**.

A deleted group, or a write on positions, is undone from the [Journal](../operations/journal.md): **Restore** on its line
recreates the group at the positions the journal kept.

A user with no right sees "Missing right".

## See also

- [Consumer groups](groups.md)
- [Messages](../data/messages.md)
- [Journal](../operations/journal.md)
- [A group falls behind](../../5-journeys/group-falls-behind.md)
