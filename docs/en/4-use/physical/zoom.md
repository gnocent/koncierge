# Rack, machine and broker

The pages that open when you zoom on one place of the map.

## Rack and machine

A **rack** page shows its machines and brokers with the same cards and layers as the map. A **machine** page has two panes: **Map** (its
brokers) and **Health** (its file systems, CPU, memory, disks and network, when the host agents are declared). A rack or a
machine that does not exist at the chosen date says so.

## Broker

Six panes, and an action bar (**Ready to restart?**, **Simulate the loss of broker**, **Take its leaders away…**,
**Move its replicas**, **Drain this broker**, Photo, Annotate):

- **Summary**: the broker in a few figures, where it sits, and links to go and see its objects.
- **Summary**: its address, leaders and followers, out of ISR, disk, produced and read, CPU and RAM, and what goes through
  it: what comes in, what goes out, by family and by consumer group.
- **Replicas**: one tile per topic it holds, in four views (**Now**, **Compare**, **In time**, **Ranking**); the colour
  follows Role, Disk, Growth 24 h or Produced.
- **Health**: indicators (Disk, Throughput, Saturation, Replication), then curves (disk, replicas, leaders...), each
  comparable with an hour earlier, yesterday or a week earlier, with the usual band. Where the server judges the measure, the
  curve draws its thresholds. The disk curve says *Full in N days* from the trend of the last 7 days, and *Not enough
  history* under 24 hours of readings.
- **Restarts**: the study "Ready to restart?" for the broker, its machine or its rack (does a partition go offline, does the
  quorum keep its majority), the three steps of a restart, its shutdowns and restarts over 24 h, and the impact.
- **Settings**: its configuration, with the gap to its peers (see [gaps.md](gaps.md)).
- **Activity**: the marks of what happened close in time, on this object or its neighbours.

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
