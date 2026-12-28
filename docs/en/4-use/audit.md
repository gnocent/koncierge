# Audit

Who did what, on every cluster of the server, and is it normal?

## What the screen shows

At the top, the verdict (nothing unusual, an unusual login or unusual hours, or hours not judged), then the gestures, the
rights granted, the logins and the refusals of the period. **Is this normal?** chooses the axis: **Account**, **Object** or
**Cluster**, over **24 h**, **7 days** or **30 days**; beyond that, only the Table reads.

- **Drawing**: a timeline with the alerts, events, operations and gestures, one row per account, object or cluster.
- **Table**: the lines one by one.

An hour is usual for an account if it has served it on at least 3 distinct days. Nobody is judged with fewer than 14 days of
known audit, nor an account without 5 days of activity. Repeated refusals followed by an entry, or a never-used account
getting in, are pointed out.

The same 365 days (`AuditKept`) decide what leaves the database of finished work: moves, replays, operations and Kafka Connect logs that ended, approvals decided or expired, silences that ended and old versions of the settings. What still runs always stays, as do the last 5 finished moves of each cluster and kind and, for the settings, the last 50 versions, the last 10 confirmed ones and the parent of the current one.

## What you can do

- Click a gesture: on the right, who, on what, on which cluster and with what outcome, then all their gestures or the
  cluster's [journal](operations/journal.md).
- **My actions** keeps your lines only. **Export** saves the list.

The audit of all accounts is open to operators and super administrators, on the clusters they operate. Secrets and message
contents are never written.

## See also

- [Journal](operations/journal.md)
- [Approvals](operations/approvals.md)
- [Security and approvals](../3-configure/security-and-approvals.md)
