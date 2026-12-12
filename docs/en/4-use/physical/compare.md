# Compare two dates

What changed in the cluster between two moments.

## What it shows

Choose a **Before** date and an **After** date, from quick choices (1 h ago, 6 h ago, yesterday, 7 d ago; now, 1 h ago,
yesterday) or a free date. The screen counts what happened between them: brokers gone, brokers joined, leaders changed, ISR
changed, partitions moved, topics and consumer groups changed. Three views:

- **By rack**: the brokers of each rack, with replicas and leaders before and after.
- **Moves**: the replicas that moved from broker to broker, as a flow.
- **Partitions**: the changed partitions, one per row.

If nothing changed, the screen says "Nothing changed between these dates". The screen opens from the Events screen
("Zoom out: Events").

## What you can do

- **Play the period**: the screen animates what changed between the two dates.
- Open a broker, a topic or a group that changed.

The dates follow the time of the readings of Koncierge; the date fields refuse an hour that a change of time skips.

## Shortcuts

A changed or moved partition opens its topic; a broker gone or joined opens its page.

## See also

- [Time travel](../time-travel.md)
- [Reassignments](reassignments.md)
- [Events](../operations/events.md)
