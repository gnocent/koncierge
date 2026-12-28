# A consumer group

The page of a consumer group: six tabs, **Activity**, **Description**, **Lag**, **Members**, **Settings** and **History**. It
opens on Activity. A share group only has Lag, Settings and History.

## What it shows

- **Activity**: a single drawing on one time scale, the period then the 6 hours to come, estimated: the produced and read rates
  with the lag between them, the topics read, the members by host, the partitions and the reservoir of unread messages.
- **Description**: what it is (members, protocol and strategy, session, commit of the positions, team, accounts), then the topic
  read, the partitions and their brokers by rack, the coordinator, and the hosts with their members.
- **Lag**: **Lag by** **Host**, **Member**, **Client rack**, **Broker**, **Broker rack**, **Subnet** or **Topic**, as a
  **Drawing** or a **Table**. The tab opens on the axis that explains the lag and gives, for each value, its share of the lag
  against its share of the load. The figures say whether it is catching up and how long before a loss.
- **Members**: the **Work counted in** **Messages** or **Partitions**, as a **Drawing** or a **Table**: brokers, members, their
  partitions, and the share of each against the equal share.
- **Settings**: **Alerts** (the rule that rings, those that watch, those switched off here) or **Access** (the ACLs that touch it,
  as Kafka computes them). The "critical" switch puts it at the top of lists.
- **History**: the rebalances, the members, the alerts and actions, the commits and the lag over the same time, as a **Drawing**
  or a **Table**. **Show** chooses the rows. Exact dates come from the internal offsets topic when Koncierge can read it,
  otherwise from the readings.

## Epoch and target (consumer protocol)

On a consumer group of the `consumer` protocol (Kafka 4.x), **Members** gives for each member its **epoch** against the one of the
consumer group, and the partitions it must give up (held, no longer in its target) or is waiting for. A member that stays behind
the epoch for more than a minute raises `group_member_lagging` (to watch) and "What to do?" names it. A normal rebalance raises
nothing, and a member only waiting for partitions is not behind. The alert does not notify by default (it is in
`alerts.exclude`). The partitions to give up are deduced from the last assignment seen up to date; they stay unknown if Koncierge
started during the rebalance. A `classic` consumer group has neither epoch nor target.

## Two quantities, never mixed

The **age of the oldest unread message** is bounded by what was observed: the upper bound stays open ("more than…") rather than
wrong. The **estimated catch-up** is the time to read what waits while the topic keeps being written.

## What you can do

At the top of the page, each with a preview per partition: **Reset** (start or end of the log, offset, date, relative),
**Align** on another position, **Prepare a new consumer group** ("Duplicate" button: empty and positioned, the original is left
alone), **Transfer the reading** to a stopped consumer group, and **Delete** (the offsets, **Clean** the other readers of its
topics, or the consumer group). On a partition, in Lag: reset it or **Skip the blocking message…**. On the page of a consumer
group reading one topic, **Purge up to its position**.

A write to positions or a deletion is undone from the [Journal](../operations/journal.md): **Restore** on its line. Without the
right, the screen says "Missing right".

## Shortcuts

A host, a broker or a topic of the drawing leads to its page; the right column opens the messages from an instant and creates an
alert.

## See also

- [Consumer groups](groups.md)
- [Messages](../data/messages.md)
- [Journal](../operations/journal.md)
- [A consumer group falls behind](../../5-journeys/group-falls-behind.md)
