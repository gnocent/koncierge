# Reassignments

Where you move replicas, and follow the moves that run.

## What it shows

- **Jobs**: every move, drain or rebalance as a timeline (or a table), with its state: running, paused, finishing, cancelling, done, cancelled.
- **A job**: once finished, a summary that sets what the preview planned against what happened (a gap of 10 % or more is marked); a view
  **From where to where** (a flow of replicas from the brokers they leave to the ones they reach; the copy is served by the
  leader of the partition) or a list; the cluster as a **map** or a **table by broker**, before and after.

## What you can do

The action bar offers **Rebalance…**, **Empty a broker…**, **Move partitions…**, **Change the replication factor…** and
**Elect the leaders…**. The jobs timeline follows the date bar; the open job, its gestures and the figures stay in the present. When none runs, the
screen says "No reassignment running" and shows its figures empty (running, partitions left, bytes left, real rate, end
estimate, cap set).

On a cluster open to actions, an operator says in three steps what leaves, from where, then where to.

1. **What leaves**: the partitions of a topic (all, or picked as blocks, or typed like `0-5, 9`), or all the copies of a broker.
2. **From where**: the brokers they are taken from, among those that hold them.
3. **Where to**: every broker at first; narrow it down.

The same screen prepares: a change of replication factor, the election of preferred leaders, a drain of a broker, a
rebalance of the cluster, and an **undo** of a finished job (its preview is read again on the present state).

A rebalance evens out criteria you switch on and order, each with its tolerance: disk, replicas, produced throughput, read
throughput, leaders. Two ceilings (CPU and network of the host) keep copies away from a loaded broker, when host metrics are
available.

The preview says, per broker, what arrives and what leaves (replicas, leaders, disk before and after), the bytes to copy and a
minimum time. Nothing is written before the confirmation; emptying a broker and rebalancing ask for the name typed again. A
running job can be paused, resumed or cancelled.

Rules Koncierge keeps: replicas stay as spread over racks and hosts as Kafka would place them, and a plan that takes a disk
past 90 % is refused. A plan kept to run or to be approved is found again by its fingerprint for 24 h, even after other previews. The wider plan that says what a looser tolerance would gain is computed once per request for 2 minutes. The leveler has a computation budget: a plan it cuts short says "computation budget reached", apart from the ceiling of partitions. The rate of a move can be changed only while it runs or is paused.

## Shortcuts

A job opens the topics and brokers it touches. A move that is paused is a problem on the home screen of the cluster.

## See also

- [Racks and brokers](overview.md)
- [Compare two dates](compare.md)
- [Operations under way](../operations/operations.md)
