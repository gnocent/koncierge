# My dashboard

This page answers: how do you compose a dashboard of your own, with the curves, rankings and flows you look at every day?

The personal dashboard is new in 0.46. It replaces no screen: on one page, it gathers the blocks you chose elsewhere.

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

Each block is adjusted with its buttons: Move up, Move down, "−" (make smaller), "+" (make bigger) and Remove. The ↗ arrow next to the title opens the screen of the object it shows. The Undo button reverts the last change; an answer of the assistant that placed several blocks is undone in one go.

## The six forms

- **Indicator**: a figure, with its small curve.
- **Line**: a measure of one or several objects over time (1 h to 15 d).
- **Bars**: a ranking of objects by a measure.
- **Heatmap**: many objects against time, at a glance.
- **Flow**: a split between topics and consumer groups, the lag in colour.
- **Cluster state**: the problems by level and the freshness of the collection, for all the clusters you can see.

Limits: 12 blocks and 16 rows (about two screens) per dashboard, and a single cluster per block, except for the cluster state. Beyond that, the assistant says to replace, remove or shrink a block.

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
