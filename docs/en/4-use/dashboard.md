# My dashboard

This page answers: how do you compose a dashboard of your own, with the curves, rankings and flows you look at every day?

The personal dashboard is new in 0.46. It replaces no screen: on one page, it gathers the blocks you chose elsewhere.

![A dashboard of a cluster: the brokers by rack filled to their disk, the topics as a treemap of their message rate, the thread of a topic with its lag on the axis, and one small curve per broker](../../assets/dashboard.png)

## Two dashboards, one star

- The dashboard of a cluster, at `/c/{id}/dashboard`: its blocks are about that cluster.
- The global dashboard, at `/dashboard`: it can show several clusters, including the state of the clusters.

As soon as you have a dashboard, a star appears in the header ("My dashboard of kafka-prod", "My global dashboard") and opens it with one click. The header of the dashboard says how many blocks it holds out of the maximum, and its height in rows.

## Composing by saying it

The simplest is to tell the [assistant](assistant.md), by keyboard or by voice with the microphone of the panel (dictation is described with the assistant). For example:

> My dashboard: my topics orders, the lag of my three consumer groups that read them, and the flow of the topics orders toward them.

The blocks appear on the page while the assistant answers. You keep control: each write of the assistant to your dashboard can be undone, and it writes only that dashboard, never the cluster.

## The empty dashboard

A cluster without a dashboard shows "Nothing saved" and three proposed blocks, computed from the collection, without a model: the consumer groups with the highest lag, the broker disk (maximum) and the topics that are growing. The "Add" button puts one in place; the phrase "Tell the assistant" gives an example to reuse.

## Pinning

- Under the curve of one measure over time that the assistant shows (not a comparison nor a ranking), the "Pin" button copies it to your dashboard. It appears only if the curve translates as it is: a window of 1 h, 24 h, 7 d or 15 d up to now.
- On a consumer group, the "Load" and "Lag" tiles have a pin which, on hover, does the same thing; it appears only live, not when you look at a past date.

A bubble says where the block went ("Pinned to your dashboard of kafka-prod") and leads to the dashboard with "See".

## The gestures

From 900 px wide, the dashboard is composed by hand. Drag a block to move it: a dashed frame shows where it will land, the neighbours step aside, and the dashboard stays packed upwards, without overlap. The handle in the bottom right corner resizes it cell by cell, within the bounds of its form; a bubble gives the size. On the keyboard, on a selected block: the arrows move it, Shift + arrows resize it, Delete removes it. On hover, it keeps the Remove button. The ↗ arrow next to the title opens the screen of the object it shows. The Undo button reverts the last change; an answer of the assistant that placed several blocks is undone in one go. A gesture that would push past 16 rows is refused, and the page says so. The dashboard is composed with the mouse or the keyboard; by touch, it is read.

Below 900 px, the dashboard is read rather than composed: one column, top to bottom.

## The wall view

The Wall view button shows the whole dashboard on the screen, without scrolling or gestures, and reloads its blocks every minute; Quit or Esc leaves it. It serves on a team screen.

## The twelve forms

- **Indicator**: a figure, with its small curve.
- **Line**: a measure of one or several objects over time (1 h to 15 d).
- **Bars**: a ranking of objects by a measure.
- **Heatmap**: many objects against time, at a glance.
- **Flow**: a split between topics and consumer groups, the lag in colour.
- **Cluster state**: the problems by level and the freshness of the collection, for all the clusters you can see.
- **Small multiples**: one small curve per object, side by side, to compare the brokers or the racks of a cluster at a glance. All the curves share one scale; ask for "each its own scale" to see the shape of each one instead.
- **Treemap**: the topics as tiles. The surface is the measure (size, messages or bytes per second), the colour is the growth of the size over the window of the block. Topics of one family (the prefix before the first dot) sit in one frame; a small block shows the families only.
- **Topology**: the racks as frames and the brokers as tiles filled to their measure (disk, leaders, traffic, partitions out of ISR), a stopped broker hatched. It always shows all the brokers of the cluster. In a large tile the curve starts at zero: the disk reads from 0 to 100% of the capacity of the broker, the other measures on one scale for the whole block. On hover, every curve of the dashboard says the value and the time of the point under the pointer.
- **Thread**: the production and the reading of a topic, or of a consumer group, on one timeline. The production is above the axis, the reading below, and the lag is drawn on the axis: you see when a reader falls behind and when it catches up. A topic shows each of its readers; a group shows all the topics it reads together. Window of 1 h, 24 h or 7 d.
- **Events**: what happened on the cluster, in five lanes: alerts, brokers, topics, operations, notes. An episode that lasts is a bar, a one-off event a dot, an episode still open runs to the right edge. A click on a mark opens the event log at that moment. Window of 24 h, 7 d or 15 d; beyond 200 entries the block keeps the most recent ones and says so.
- **Saturation**: the time left before a disk is full, from the measured trend: the share used, "full in N days" and the date. Per broker, per rack (the disk closest to full among its own) or per machine (its file systems, when several brokers share one). Disks that are stable or going down are counted, not drawn. The block says when the projection is switched off in the settings of the cluster, and when the measures are too young to project.

Limits: 12 blocks and 16 rows (about two screens) per dashboard, and a single cluster per block, except for the cluster state. When the 16 rows are full, a block added by the assistant makes room: it shortens the others, never below the minimum of their form, and takes a smaller size if it must. Beyond 12 blocks, or when even that is not enough, the assistant says to replace, remove or shrink a block.

## When the object changes or disappears

- An object absent from the collection: the block stays, with "absent from the collection since …"; it does not disappear silently.
- An unreachable cluster: the block is greyed out and carries the date of its last values.
- A cluster you no longer have the right to see, in the global dashboard: "Not accessible".

## On the MCP side

The same gestures exist over MCP: the `dashboard_*` tools read and compose the dashboard (see the [MCP tools](../reference/mcp-tools.md)).

## See also

- [The assistant](assistant.md)
- [MCP tools](../reference/mcp-tools.md)
- [Time travel](time-travel.md)
