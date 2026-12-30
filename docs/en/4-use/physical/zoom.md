# Rack, machine and broker

The pages that open when you zoom into a place of the map.

## Rack and machine

Both open on **Description**: the verdict (the share of the cluster's traffic, and whether it can stop), the figures, then the map
reframed, with the same **View** choice as on [Racks and brokers](overview.md).

- A **rack** shows its machines and brokers, with their topics and leaders.
- A **machine** shows its brokers, the disk of each and, when the host agent answers, its CPU, its memory and its other mount points.

The column on the right says what happens if it stops: readable, writable, leaders to elect again, quorum, topics and consumer
groups touched. **Simulate its stop** draws it.

The **Activity** pane shows the same place over time. A machine also has a **Health** pane: a tank per disk, then Kafka by broker,
CPU and memory, disk and network on one axis.

## Broker

Seven panes. The action bar offers **Simulate its stop**, **Move its replicas** and **Drain**.

- **Description** (default): where it sits, what it holds, its disks, its essential settings; folded, what goes through it and its
  identity.
- **Activity**: the broker over time: what is written and read, its resources, the brokers of its rack and its disk.
- **Replicas**: its partitions by topic, those it leads and those it follows, where it copies from and to whom. **Replicas by**
  Disk, Growth or Produced; **Drawing**, **Time** or **Table**.
- **Health**: the disk, its place among the others in writes, then on one axis Kafka against its rack, replication and ISR,
  leaders, CPU and memory, disk. The **Write** choice shows the path of a write and the duration of each step, the rule of the
  time, then three bands over time (write, threads, batches): see [Slow writes](slow-writes.md).
- **Restarts**: can it stop now, for the broker, its machine or its rack (minimum of copies, quorum, controller, others stopped).
  Three steps: **Take away** its leaders, restart Kafka by hand, **Give back** its leaders. Below, its past restarts.
- **Settings**: **What differs** from the other brokers, or **All**. A secret stays masked.
- **History**: what changed on this broker and its neighbours, under the curves of writes and reads, leaders, copying and disk. A
  period not measured is hatched.

## Shortcuts

**Zoom out** goes back to the rack or the machine, **On the map** returns to the map. The column on the right leads to the topics
and consumer groups touched.

## See also

- [Racks and brokers](overview.md)
- [Reassignments](reassignments.md)
- [Broker and host metrics](../../3-configure/broker-host-metrics.md)
