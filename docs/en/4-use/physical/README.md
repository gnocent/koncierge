# Physical view

The menu that shows the cluster as machines: racks, hosts, brokers, their replicas and their disks.

Use it when the question is "where": where is the problem, what would a loss hit, what differs between the brokers.

| Screen | It answers | Page |
|---|---|---|
| Racks and brokers | Where is everything, and how is each broker? | [overview.md](overview.md) |
| Rack, machine and broker | What does this one place hold and how does it behave? | [zoom.md](zoom.md) |
| Reassignments | Which replicas move, from where to where, and how far along? | [reassignments.md](reassignments.md) |
| Versions | Which version and features does each broker run? | [versions.md](versions.md) |
| Gaps | Which broker stands apart from its peers? | [gaps.md](gaps.md) |
| Compare two dates | What changed between two moments? | [compare.md](compare.md) |

## How the drawings read

- The colour of a block is its level: healthy, to watch (under-replicated), to handle (offline or under `min.insync.replicas`), no measure (grey, hatched).
  A colour never carries a figure alone: the figure is always written or in the tooltip.
- The rack is the `broker.rack` of the brokers: an availability zone, a datacenter or a physical rack.
- Several brokers on one host are a first-class layout: the machine is a box, the brokers are cards in it.

## See also

- [Time travel](../time-travel.md)
- [Moving replicas safely](reassignments.md)
- [Broker and host metrics](../../3-configure/broker-host-metrics.md)
