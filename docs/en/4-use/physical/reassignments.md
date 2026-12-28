# Reassignments

Where replicas are moved: when it will be done, and what holds it back.

## What the screen shows

During a job, the verdict (on its way, held back, paused, nothing moving, being cancelled), the estimated end and the figures of
the copy. **Running** or **Past** chooses the jobs, then three forms:

- **Drawing**: the brokers that give, the job, the brokers that receive, with what is copied and what remains.
- **Time**: the copy over time, with the estimated end.
- **Table**: a row per partition.

A finished job says its real duration against the one estimated at launch. A move started outside Koncierge and a throttle left
behind are reported. With nothing running, the screen says "No partition moves". It reads in the present.

## What you can do

The action bar offers **Rebalance…**, **Empty a broker…**, **Move…**, **Replication…** and **Elect leaders…**. On a cluster open
to actions, a move is prepared in three steps: what leaves, from where, then where to.

A rebalance evens out the criteria you switch on and order, each with its tolerance: disk, replicas, produced rate, read rate,
leaders. Two caps (host CPU and network) keep copies away from a loaded broker, when host metrics are available.

The preview says, per broker, what arrives and what leaves, the bytes to copy and a minimum time. Nothing is written before the
confirmation; emptying a broker and rebalancing ask you to retype the name. A running job can be paused, resumed or cancelled, and
a finished job can be undone (its preview is read again on the present state).

Rules Koncierge holds: replicas stay as spread across racks and hosts as Kafka would place them, and a plan that would push a disk
past 90% is refused. A plan kept for execution or approval is found again by its fingerprint for 24 h. The wider plan that says
what a looser tolerance would gain is computed once per request for 2 min. A plan cut by the computation budget says so. The rate
of a job can only be changed while it runs or is paused.

## Shortcuts

A broker or a machine of the drawing is detailed on the right, then opens its page. A paused move is a problem on the home of the
cluster.

## See also

- [Racks and brokers](overview.md)
- [Compare two dates](compare.md)
- [Running operations](../operations/operations.md)
