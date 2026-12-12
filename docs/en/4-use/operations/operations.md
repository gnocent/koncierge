# Operations

This page answers: which maintenance is declared or running on the cluster, and how did it go?

## What it shows

Three panes (**In progress**, **Declared**, **History**):

- **In progress**: the operation followed unit by unit (one broker, machine or rack), with the advice of the moment.
- **Declared**: operations that are programmed, in progress or ended.
- **History**: everything that happened, declared or not, as a Timeline or a Table. Rows: Declared, Reassignments,
  Outside Koncierge, Restarts seen. A bar opens its report on the right.

Kinds you can declare: Rolling restart, System patches, Version upgrade. Declaring writes nothing on the cluster.

## How to read it

The origin tells who started a change: Declared, Started by Koncierge, or Outside Koncierge (replica changes seen with
no declaration). A restart nobody declared is still seen and checked: Left, Catching up, Checked, To look at.
A report lists what happened nearby during the window: restarts, brokers gone, log directories changed, groups that
rebalanced.

## What you can do

- Declare an operation (operators), end it, or mark a restart seen.
- Start from here: Declare an operation, Elect the leaders (preview first; greyed out on a cluster closed to
  actions), or Rebalance, which opens Reassignments with its scope and preview.
- Filter the history by origin.

## See also

- [Reassignments](../physical/reassignments.md)
- [Events](events.md)
- [Rebalance journey](../../5-journeys/rebalance.md)
