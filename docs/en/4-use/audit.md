# Audit

This page answers: who did what on any cluster of the server, and what did Koncierge read?

## What it shows

The audit trail of the whole server, across clusters. It is the [Journal](operations/journal.md) without the cluster filter,
with one more dimension, **Cluster**. Indicators: All, Gestures, Readings, Changes seen, Refusals, Retention. Views:
**Timeline** and **Table**; "One line per" author, object or cluster; counts by hour or day.

Gestures, readings and refusals are kept 365 days; the changes seen are kept as long as the events of each cluster. The screen
states both. **Older entries** loads further back.

The same 365 days (`AuditKept`) decide what leaves the database of finished work: moves, replays, operations and Kafka Connect logs that ended, approvals decided or expired, silences that ended and old versions of the settings. What still runs always stays, as do the last 5 finished moves of each cluster and kind and, for the settings, the last 50 versions, the last 10 confirmed ones and the parent of the current one.

## What you can do

- Filter by period, type of action, nature, author, object or text; click a column of the counts to keep that period.
- **My actions** keeps your own lines. **Export** saves the list.

It is open to operators and super administrators. Secrets and message contents are never written.

## See also

- [Journal](operations/journal.md)
- [Approvals](operations/approvals.md)
- [Security and approvals](../3-configure/security-and-approvals.md)
