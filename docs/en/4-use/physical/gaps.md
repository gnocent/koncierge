# Gaps

Which broker stands apart from its peers.

## What it shows

A band of indicators on top (produced, read, disk, leaders, settings that differ, versions in service), then the **Spread
between the brokers**, as **Bars** or a **Table**. Pick the **Measure** (Replicas, Leaders, Disk, Produced, Read, CPU,
RAM), group **By** broker or rack, and **Sort** by gap or by number. Each broker shows its value and its gap to the mean
(pale band ±25 %, orange from 25 %, red from 50 %). The data can be exported as CSV or JSON.

Below:

- **Configurations that differ**: over the tracked keys, a grid of the brokers for each key whose value is not the same on
  all of them, with the majority value; the other keys are counted as identical.
- **Mixed versions**: the brokers that do not run the same version, or "Same version everywhere".

The overview links here with its **Spread ↗** link ([overview.md](overview.md)).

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
