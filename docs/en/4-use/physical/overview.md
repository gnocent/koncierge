# Racks and brokers

The first screen of the Physical view: what the cluster looks like now, and what is wrong with it.

## What it shows

A band of figures sits on top: brokers online, topics, consumer groups, produced and read rates, storage. It is the one band of the product: tiles of at least 150 px, folding on two equal rows at 1280 px when the right column is open; a click anywhere on a tile leads where its arrow leads.

Four views of the same overview, as toggles (icons):

- **Map**: one column per rack, one box per machine, one card per broker. A card shows the disk, CPU and RAM as half-dials,
  then bars for replicas (leaders, followers, out of ISR), produced and read. A **Layer** selector (Throughput, Disk,
  Leaders, Replication, Requests) sets what the bars stress; a layer without a figure is greyed. A broker far above the
  mean is a "hot point". Beyond a few dozen brokers the map becomes dense: one line per machine, one cell per broker.
- **Flow**: the rates drawn as a flow, from the producers (by family) to the brokers by rack, then to the readers
  (consumer groups), with the replication traffic of each rack; Throughput and Replication are its two choices.
- **Evolution**: a grid, one row per broker, over the period; choose the measure (Replicas, Leaders, Disk, Growth, Produced,
  Read, CPU, RAM). A cell is the peak of its step, coloured against the median of the brokers.
- **Table**: one row per broker: rack, machine, state, disk, in, out, leaders, curve.

A **Spread ↗** link next to the toggles opens the Gaps screen ([gaps.md](gaps.md)).

Beside the drawing, the **Detail** panel says "Nothing severe" or how many points are to watch, counts what is offline,
under-replicated or under `min.insync.replicas`, then lists the **Items at risk**, grouped by cause (a rack, a machine or a
broker lost, a disk that fills, consumer groups behind, topics without reader...). Each has "What to do?", "Just before" and
"Photo". A cluster that is read incompletely says so, and the previews that depend on a full reading are refused until it
is complete.

## What you can do from it

- Open a rack, a machine or a broker ([zoom.md](zoom.md)).
- Ask what happens if this rack, host or broker goes down ("What if it falls", or **Simulate a loss** in the action bar): the
  loss is simulated on the map, nothing is sent to Kafka.
- Use **Just before** on an item at risk to see the minutes before it.
- Start **Rebalance** or **Leaders** from the action bar, or re-read and export the map as JSON.
- Open the reassignments ([reassignments.md](reassignments.md)) from a problem that calls for a move.

## Shortcuts

A broker leads to its page (replicas, health, restarts); a machine to its brokers and health; the figures of the band lead
to Data, Consumption and the flow; an item at risk to the topics and groups it touches.

## See also

- [Rack, machine and broker](zoom.md)
- [Reassignments](reassignments.md)
- [Alerts](../operations/alerts.md)
