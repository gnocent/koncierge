# Consumer groups

The list of the consumer groups of a cluster: which ones are behind, since when, and what they have in common.

## What it shows

On top, the number of consumer groups behind, then the unread messages and the oldest one, the share read of what is produced,
those without member and the unstable ones. A consumer group is behind when its oldest unread message has waited 60 s or more,
in red from 5 minutes.

**Seen by** picks the axis:

- **Consumer group**: one row each, the worst first, with the delay, the unread messages over the period, the reading against the
  production and the margin before the retention erases messages. When rows are low or many, the detail moves to a bubble and
  the rest folds into "N others".
- **Machine**, **Sub-network**, **Broker** (the leader of the partitions), **Topic**: what the late consumer groups have in common.
- **Size**: the area follows the partitions, by family when there are many.

The **Table** view lists the same consumer groups, with more columns to tick. The list covers the four types (classic, consumer,
share, streams). The state and its colour are computed by the server, as on the sheet.

## What you can do

Filter by name or by topic read, and with the drawer of the field: team, type, state, trend, minimum lag… A click on an object
describes it on the right, with its links. At the foot of that column: photo, annotation of the chosen consumer group, export.

## Shortcuts

The right column opens the sheet of the consumer group, its lag and its members ([group.md](group.md)), or the chosen topic.

## See also

- [A consumer group](group.md)
- [Flow](flow.md)
- [Streams](streams.md)
