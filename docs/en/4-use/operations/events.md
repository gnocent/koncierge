# Events

This page answers: what happened on the cluster, in which order?

## What it shows

The events of the period read, over up to 15 days: brokers, consumer groups, topics, rights, alerts, configuration and
leaders, one line per capture and type. Indicators: events, severe, to watch, objects touched, notified, gaps.

Two views: **Frieze** (one row per object over the period, marks sized by how many events they sum up) and **List**.

## How to read it

- A hatched stretch is a gap: the log of the metadata saw nothing there. It is a hole, not a calm.
- A dashed line is a landmark (first incident, reassignment); annotations are listed under the frieze.
- Click a mark: its sheet opens on the right with the object, the before and after, and who was notified
  ("nobody: information only" when no rule fired).

Advice under the title: start with the oldest severe event, then read what follows it.

## What you can do

- Filter by gravity, kind or object; search an object by name.
- From a sheet: see the object, or compare before and after (it opens [Compare two dates](../physical/compare.md)).
- Annotate the cluster, so a note shows on the frieze.
- Export the journal as the screen shows it.

An alert, or the trail of a crossing, opens this screen on the hour around the fact.

## See also

- [Time travel](../time-travel.md)
- [Alerts](alerts.md)
- [Broker down](../../5-journeys/broker-down.md)
