# Operations

This page answers: which maintenance is running on the cluster, and which interventions took place?

## What it shows

- **Running**: the declared operation, followed broker by broker, with **What to do?**. Its expected alerts are held back.
- **History**: every intervention, declared or not. At the top, the restarts never declared, the declared operations and those
  launched here. As a **Drawing**, a timeline (Declared, Launched here, Restarts seen, Outside Koncierge) beside the alerts,
  events and gestures; or as a **Table**.

Kinds you can declare: rolling restart, system patches, version upgrade. Declaring writes nothing on the cluster. A restart
nobody declared is still seen and checked.

## What you can do

- **Declare an operation** (operators) or end it.
- **Elect leaders** (preview first) or **Rebalance**, which opens the reassignments.
- On a chosen intervention: **Full report** (what happened around it during the window), or annotate it.

## Shortcuts

**Versions** opens the versions of the brokers, **Events at the same moment** opens the [events](events.md).

## See also

- [Reassignments](../physical/reassignments.md)
- [Events](events.md)
- [Journey: rebalance](../../5-journeys/rebalance.md)
