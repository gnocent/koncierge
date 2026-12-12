# Security

This page answers: which ACLs, accounts and quotas does Kafka report now, and what may a principal do?

## What it shows

The cluster as Kafka says it now. The screen has no history. Three tabs: **ACLs**, **Users** (SCRAM accounts: name,
mechanism, iterations, never a secret) and **Quotas**. The button **Rights of a principal…** lists every resource reached by
the ACLs that name it. Views: Flow of the rights and Table. Topic and group pages have a "Who has access" section.

## How to read it

Rights are computed the way Kafka's standard authorizer does: a denial wins; Read, Write, Delete and Alter allow
Describe. What Koncierge cannot know (super users) it says rather than guesses. A part that cannot be read says why
(no authorizer, a missing right) instead of showing empty. A change of an ACL made outside Koncierge shows in
the [Events](../operations/events.md).

## What you can do

- Filter by principal, resource, operation or team.
- On a cluster open to security actions: **New ACL…**, **Account…**, **Quota…** and the matching removals; create or delete ACLs (also from a producer or consumer recipe), create,
  reset or remove SCRAM accounts, set or remove quotas. The preview says who gains and loses rights; a change that
  would lock out Koncierge is refused. The password is shown once.
- The assistant can prepare an ACL, never run it.

## See also

- [Security and approvals](../../3-configure/security-and-approvals.md)
- [Approvals](../operations/approvals.md)
- [Assistant](../assistant.md)
