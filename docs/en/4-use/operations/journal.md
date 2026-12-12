# Journal

This page answers: who did what on this cluster, from where, and with what result?

## What it shows

The audit trail of the cluster: gestures, readings and refusals, kept 365 days; the changes seen are kept as long as the events of each cluster
(180 days by default). Views: **Timeline** and
**Table**, with counts by hour or day, by who and by where. Indicators: All, Gestures, Readings, Changes seen, Refusals, Retention. Types of action: Topics, Consumer groups and positions, ACLs and
quotas, Connect, Schemas, Messages, Reassignments and replays, Approvals, Platform.

## How to read it

Each entry names the author and the way: the interface, the assistant panel, MCP (with the token name), or a platform
access. Changes made outside Koncierge that it saw are counted too. Secrets and message contents are never written.

## What you can do

- Filter by kind, author or text; click a column of the counts to keep that period.
- **My actions** keeps your own entries; **All my clusters** opens the same list across clusters.
- **Restore** on a gesture line puts back positions it changed, or recreates a deleted group, after a preview.
- Export the list.

The server-wide trail is the [audit](../audit.md) screen.

## See also

- [Approvals](approvals.md)
- [Assistant](../assistant.md)
- [Security and approvals](../../3-configure/security-and-approvals.md)
