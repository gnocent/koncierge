# Journal

This page answers: what was done on this cluster, and with what result?

## What it shows

At the top, what was done over the period: readings, gestures, refusals, by how many accounts. The **Drawing** places the
gestures on the same timeline as alerts, events and operations, ranked by **Account** or by **Object**. The **Table** gives one
line per entry.

Each entry names the author and the way: the interface, the assistant panel, MCP (with the token name) or a platform access.
Changes made outside Koncierge that it saw are counted too. Secrets and message contents are never written. Gestures,
readings and refusals are kept 365 days; the changes seen as long as the events of the cluster (180 days by default).

A gesture that Kafka did not answer is neither counted as failed nor said refused: it is counted apart, "unanswered", in amber, and the advice says to check on the cluster before doing it again.

## What you can do

- Search an account or an object; keep your own entries with **My actions**.
- **Restore** a gesture: put back the positions it changed, or recreate a deleted consumer group, after a preview.
- At the foot of the column: photo, annotation, export.

## Shortcuts

**Audit of all clusters** opens the [trail of the whole server](../audit.md).

## See also

- [Approvals](approvals.md)
- [Assistant](../assistant.md)
- [Security and approvals](../../3-configure/security-and-approvals.md)
