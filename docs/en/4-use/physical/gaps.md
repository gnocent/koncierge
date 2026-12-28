# Gaps

Which broker stands apart from its peers.

## What it shows

The verdict and the figures on top, then a line per broker, set by rack, as a **Drawing** or a **Table**, by **Broker** or
by **Rack**: replicas, leaders, disk, written, read, CPU, memory and settings. The pale stripe is where the neighbours stand
(the median); the thin line is the mean. A broker holding twice as much, or half as much, stands out. From 25 brokers on,
those nothing sets apart share one line per rack. The data can be exported as CSV or JSON.

An empty broker, or one with half of what the others hold, is named apart. A missing measure is said "not measured" and
takes the green away. The column on the right says what to do (nothing at a past date) and details the chosen broker.

## How to read it

A broker far from the others is not a failure by itself: a broker added last week is expected to be lighter. A gap that
grows, or a setting that differs on one broker only, is what to look at.

## What you can do

Open the broker on a gap, then the reassignments to even out the load ([reassignments.md](reassignments.md)). Nothing here
writes to Kafka.

## Shortcuts

A broker (↗) opens its page, and the Settings pane shows its configuration against its peers.

## See also

- [Versions](versions.md)
- [Reassignments](reassignments.md)
- [Rack, machine and broker](zoom.md)
