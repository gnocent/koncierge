# Events

This page answers: what happened on the cluster, and in what order?

## What it shows

At the top, the main fact of the period (a stopped broker, an alert), the alerts that followed, the partitions touched and the
time not collected.

The **Drawing** is a timeline: alerts, events (brokers, partitions, consumer groups, topics, access, schemas), operations and
gestures, on one scale. The moment of the fact is enlarged, and a "follows the cause" line ties what comes from it. A hatched
stretch was not collected: a gap, not a calm. The **Table** lists the same facts.

**What to do?** says where to look, for instance when no gesture and no declared operation explains a stop.

## What you can do

- Search an object or an account, filter by severity under the drawing.
- Click a mark: the right column describes the fact.
- **Declare an operation** or **Elect the preferred leaders**.
- At the foot of the column: photo, annotation, export.

## Shortcuts

Depending on the fact chosen: **Open the broker**, **Just before**, **Compare before and after**
([Compare two dates](../physical/compare.md)), **Its alerts**.

## See also

- [Time travel](../time-travel.md)
- [Alerts](alerts.md)
- [A broker is down](../../5-journeys/broker-down.md)
