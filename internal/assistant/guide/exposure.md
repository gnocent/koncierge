# Exposure: what the loss of one broker, machine or rack would do
tags: issue:exposed_broker, issue:exposed_machine, issue:exposed_rack, exposure, resilience, rack awareness, placement, replication factor, risk, spread

Koncierge simulates the loss of each broker, each machine and each rack, and lists the topics that would then go offline or under min ISR:
- exposed_broker: losing a single broker would take these topics offline or under min ISR, typically a replication factor of 1, or of 2 with min.insync.replicas 2.
- exposed_machine: their replicas are too concentrated: two copies of a partition on brokers of the same machine.
- exposed_rack: two copies of a partition in the same rack, so that losing the rack leaves too few.

Remedies:
- Raise the replication factor (placement.replication), usually to 3 with min.insync.replicas 2.
- Spread the copies: a rebalance (placement.rebalance) or a reassignment (placement.move) puts each copy in its own rack and on its own host, as Kafka's rack awareness would.
- A topic of factor 1 is exposed by design: say so, it may be deliberate (scratch data).

Rack rule: never more copies of a partition in a rack than Kafka would put there; inside a rack, the same for hosts. The preview of every move checks it.
