# Physical view

The menu that shows the cluster as machines: racks, hosts, brokers, their replicas and their disks.

Use it when the question is "where": where the problem is, what a loss would touch, what differs between brokers.

| Screen | It answers | Page |
|---|---|---|
| Racks and brokers | Where is the work, who stands out, what is lost if something stops? | [overview.md](overview.md) |
| Rack, machine and broker | What does this exact place hold, and can it stop? | [zoom.md](zoom.md) |
| Slow writes | Does Kafka slow my writes down, and what to change? | [slow-writes.md](slow-writes.md) |
| Reassignments | When will it be done, and what holds it back? | [reassignments.md](reassignments.md) |
| Versions | Where is the upgrade, and who can be stopped now? | [versions.md](versions.md) |
| Spread | Which broker does not carry the same thing as the others? | [gaps.md](gaps.md) |
| Compare two dates | What changed between two moments? | [compare.md](compare.md) |

## How to read the drawings

- A rack is the `broker.rack` of the brokers: an availability zone, a datacentre or a physical rack.
- Several brokers on one host is a common layout: the machine is a box, the brokers are cards inside it.

## See also

- [Travelling in time](../time-travel.md)
- [Moving replicas safely](reassignments.md)
- [Broker and host metrics](../../3-configure/broker-host-metrics.md)
