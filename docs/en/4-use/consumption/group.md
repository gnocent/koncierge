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
- **Lag**: two views, **Map** and **Trajectory**.
  - **Map** is an X-ray of the lag along seven axes: member, machine, client rack, sub-network, broker, broker rack and topic. It
    opens on the most telling axis, with a head sentence such as "100 % of the lag on machine X, for 27 % of the load", and lists the
    axes that have a single value (they explain nothing). Without a lag, it compares the share of partitions with the share of the
    rate read. When no value stands out, it says so. Two forms: **Map** and **Table**; "Group by" changes the axis.
  - **Trajectory** puts on one time axis the rate produced and the rate read, the lag, the age of the oldest unread message, the
    projection (catches up or diverges) and the lanes of retention. The partitions in time are grouped by the same axis. Beyond the
    retention the lag is written in messages, and the loss is said.
- **Members**: two views. **Chain** follows the data from machine to member, partition and broker. **Balance** gives the share each
  member carries against the fair share, and marks the equal one. Groups that assign their own partitions are recognized, and
  judged by their positions.
- **Settings**: "Who has access" (the ACLs that touch the group, as Kafka computes them), the alert rules that watch it
  with a link to create one, and a link to the saved positions.
- **History**: commits (Bars or Table), rebalances in full (Ribbon) and events; the exact dates come from the internal offsets
  topic when Koncierge may read it, otherwise from the captures, and the screen says which.

## Epoch and target (consumer protocol)

On a group of the `consumer` protocol (Kafka 4.x), the **Members** pane shows one card per member: its **epoch** against the
epoch of the group, and its **target**, the assignment the group decided for it. Three kinds of partition: held and kept, **to
give up** (held, no longer in the target) and **awaited** (in the target, not yet received). The epoch rail puts the members
behind to the left of the epoch of the group; the status line and the summary say the epoch, and the Balance tile says the
partitions without a member.

A member that stays behind the epoch of its group for more than a minute raises `group_member_lagging` (To watch): the verdict
becomes "To watch" and "What to do?" names the member, with a "Member ↗" shortcut. A normal rebalance lasts a few seconds and
raises nothing; a member that only awaits partitions is not behind. The problem is on screen, but it does not notify by default
(it is in `alerts.exclude`). The API gives `lagging` (member id, date of the first reading that saw it behind), and each member behind carries `to_give_up`, the partitions it must
still give up: the broker reports it as holding only what it keeps, so this is deduced from the last assignment the collection saw it
hold up to date, less its target (absent if Koncierge started during the move).

A `classic` group or a share group has neither epoch nor target: the screen says so and draws nothing.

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
