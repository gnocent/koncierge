# Security

This page answers: who may read and write what, with which accounts and which limits?

## What it shows

The cluster as Kafka says it now, without history. Three tabs:

- **ACL**: who may write and read each resource, **By resource** or **By account**, with the rights given to every account,
  the denials and the super.users.
- **Accounts**: the SCRAM accounts, what they read and write, their mechanism and iterations, those to review first. Never a
  secret.
- **Quotas**: the limits per broker, the most precise rule first, and those with no effect.

Each tab is read as **Drawing** or **Table**. Rights are computed the way Kafka's standard authorizer does: a denial wins;
Read, Write, Delete and Alter allow Describe. What cannot be read (no authorizer, a missing right, super.users the brokers do
not say) is announced, not guessed.

## What you can do

- Search an account or a topic; ask **Who can?**.
- On a cluster open to security actions: **New ACL…**, **Remove ACLs…**, **New account…**, **Change its secret…**,
  **Remove the account…**, **New quota…**, **Change the limit…**, **Remove a quota…**. The preview says who gains and loses
  rights; a change that would lock out Koncierge is refused. A password is shown once.
- The assistant can prepare an ACL, never run it.

## Shortcuts

The right column opens **Its rights, one by one**, the topics, the consumer groups, the notes and the journal.

## See also

- [Security and approvals](../../3-configure/security-and-approvals.md)
- [Approvals](../operations/approvals.md)
- [Events](../operations/events.md)
