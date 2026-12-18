# A consumer group

The page of one group; the reading of one topic by the group opens under it. Six panes; it opens on **Activity**.

## Panes

- **Activity**: the alerts first (lost coordinator, blocked partitions, the verdict when it is not healthy, manual management,
  the banner of rebalances), an identity line (state, protocol, strategy, members and machines, topics read, partitions,
  coordinator), a band of five tiles (Load, In and out, Lag, Size, Balance, each with its small curve; the band is the common one: a tile is never coloured graver than the group when it is Healthy or To watch, and a click anywhere on it leads where its arrow leads) and the thread: one
  shared time axis and five lanes. **Flow**: what is produced in the topics read above the axis, what the group reads mirrored
  below, the lag between them, and the read ribbon that splits towards the machines. **Topics read**: one line per topic,
  tinted by its lag; click one to isolate it. **Members**: one line per member, grouped by machine, tinted by the rate read,
  with the gap of the moment ("from X to Y msg/s (×n)"). **Partitions**: the lag converted into a duration, with on the right
  the lag of the moment, the peak of the window and the legend (0 / 1 min / 5 min / 15 min +). **Reservoir**: what is left to
  read and the margin before loss.
- **Description**: what the group is: identity, the flow of the group (topics read, the group, then machines or partitions and
  members, with a side panel), the coordinator and the leader, the clients and mentions (Connect, Streams), the
  **Assignment** (one cell per partition of a topic, coloured by member), the essential settings (protocol, strategy, session
  timeout), and the Access and Team cards. A share group has no Description.
- **Lag**: opens on the verdict ("Healthy" or what is wrong) and a band of figures, then the lag by topic, on one absolute
  scale: **Map** (by partition, grouped by topic), **Time**, **Retention** (a group the retention is catching up with is flagged
  before it loses messages), **Curves**, **Heatmap**, **Table**.
- **Members**: **Balance** (the share each member carries against the fair share), **Map**, **Machines**, **Time**, **Table**.
  Groups that assign their own partitions are recognized, and judged by their positions.
- **Settings**: "Who has access" (the ACLs that touch the group, as Kafka computes them), the alert rules that watch it
  with a link to create one, and a link to the saved positions.
- **History**: commits (Bars or Table), rebalances in full (Ribbon) and events; the exact dates come from the internal offsets
  topic when Koncierge may read it, otherwise from the captures, and the screen says which.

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
