# Rack, machine and broker

The pages that open when you zoom on one place of the map.

## Rack and machine

A **rack** page shows its machines and brokers with the same cards and layers as the map. A **machine** page has two panes: **Map** (its
brokers) and **Health** (its file systems, CPU, memory, disks and network, when the host agents are declared). A rack or a
machine that does not exist at the chosen date says so.

## Broker

Seven panes, and an action bar (**Ready to restart?**, **Simulate the loss of broker**, **Take its leaders away…**,
**Move its replicas**, **Drain this broker**, Photo, Annotate). The page opens on **Activity**.

- **Activity**: the broker over time, on a single axis, from the chosen window to now. At the top, its identity (rack,
  machine, version, leaders and followers) and five indicators: the load of its machine, what is written and read, the
  replicas out of ISR, the disk, and its balance against the other brokers. Below, four lanes: **Flow** (what producers
  write above the axis, what consumers read below it, replication hatched; the ribbon opens on its topics), **Resources**
  (CPU, memory, network, request queue, with thresholds where the server judges the measure), **Its rack** (one row per
  broker of the rack, to see who carries what) and **Reservoir** (the disk, its slope and the date it would be full). A
  stopped broker says so, and the time it was down is hatched. Without a host agent, what is not measured reads "not
  measured", never zero.
- **Description**: what the broker is. **Where it sits** (its rack, its machine, its neighbours), **What it carries** (its
  topics, the area follows the size on disk, the tint the share of leaders), its **Disks** (one log directory per row), its
  **Essential settings** (version, listeners, threads, replication throttle, marked when they differ from the other
  brokers). Below, two folded blocks, opened by a click on their title: **What goes through the broker** (what comes in,
  what goes out, by family and by consumer group) and its detailed **Identity**. Last, links to its other panes.
- **Replicas**: one tile per topic it holds, in four views (**Now**, **Compare**, **In time**, **Ranking**); the colour
  follows Role, Disk, Growth 24 h or Produced.
- **Health**: the process of the broker (CPU, memory, deleted per second, lag of the partitions it leads), indicators
  (Disk, Throughput, Saturation, Replication), then curves (disk, replicas, leaders...), each
  comparable with an hour earlier, yesterday or a week earlier, with the usual band. Where the server judges the measure, the
  curve draws its thresholds. The disk curve says *Full in N days* from the trend of the last 7 days, and *Not enough
  history* under 24 hours of readings.
- **Restarts**: the study "Ready to restart?" for the broker, its machine or its rack (does a partition go offline, does the
  quorum keep its majority), the three steps of a restart, its shutdowns and restarts over 24 h, and the impact.
- **Settings**: its configuration, with the gap to its peers (see [gaps.md](gaps.md)).
- **History**: the marks of what happened close in time, on this object or its neighbours.

## What you can do

- Take its leaders away, restart, give them back: the guided steps of a restart, each a previewed gesture.
- Move its replicas or drain it: see [reassignments.md](reassignments.md).
- Simulate its loss, and see the consumer groups it would hit (**Impact flow**, or **Consumer group list**).

## Shortcuts

Each topic of the broker opens in Data; each consumer group affected opens in Consumption.

## See also

- [Racks and brokers](overview.md)
- [Reassignments](reassignments.md)
- [Broker and host metrics](../../3-configure/broker-host-metrics.md)
