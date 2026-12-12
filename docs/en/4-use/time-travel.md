# Time travel

This page answers: how do I look at the cluster as it was, and compare two moments?

## The time bar

At the foot of every cluster screen, the time bar shows a window from 1 hour to 15 days. Each slice takes the colour of
the worst cluster health seen in it; small bars count events (red when some are severe); an empty slice has no history,
a hatched one is a gap. Unfold or fold it with its toggle.

- Drag, or click, to choose the date: "State shown:" tells the date in force.
- Choose the window (1h, 6h, 24h, 7d, 15d); it also sets the columns of heatmaps and curves.
- Play replays quickly the 30 minutes before the date, or around a selected issue; pause, resume, stop.
- A rail lists annotations and declared changes of the period.

## The date in the address

The date is in the address (`at=`) with the window (`win=`): copy the link and a colleague sees the same moment.
Links between screens keep it.

## Screens that ignore the date

Alerts, Replays, Approvals, Reassignments and Messages read the present; the Journal lists every action; Compare has two dates of its own.
Security is always read now. The bar says so.

## Compare two dates

[Compare two dates](physical/compare.md) puts "Before" and "After" side by side (presets: an hour ago, the day before,
now, or a free date): brokers gone, replicas moved, leaders changed, partitions and groups changed.

## See also

- [Events](operations/events.md)
- [Use Koncierge](README.md)
- [Broker down](../5-journeys/broker-down.md)
