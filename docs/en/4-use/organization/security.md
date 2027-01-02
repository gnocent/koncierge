# Security

This page answers: who may read and write what, with which accounts and which limits?

## What it shows

![The rights by team: who comes into the topics of the Catalogue team](../../../assets/security.png)

The cluster as Kafka says it now, without history. Three tabs:

- **ACLs**: who may write and read each resource, **By resource**, **By account** or **By team** (the accounts of a team facing the
  topics of another), with the rights given to every account, the denials and the super.users.
- **Accounts**: what each account reads and writes, those to review first, in three blocks by origin: **Passwords** (the SCRAM
  accounts, their mechanism and iterations), **Certificates** ([their own page](accounts-by-certificate.md)) and **Unknown origin**.
  Never a secret.
- **Quotas**: the limits per broker, the most precise rule first, and those with no effect.

Each tab is read as **Drawing** or **Table**. Rights are computed the way Kafka's standard authorizer does: a denial wins;
Read, Write, Delete and Alter allow Describe. What cannot be read (no authorizer, a missing right, super.users the brokers do
not say) is announced, not guessed.

## Filtering the ACLs by machine

As a **Table**, the filters of the **ACLs** tab include the machine an ACL is limited to (its host), between Operation and Team.
Each block shows its count: the machines with the most ACLs, and **no limit** for `*`. Beyond eight machines, the first
six remain and a field, "Another of the n machines…", finds the others by a piece of address. The block does not appear when
no ACL is limited to a machine.

- A block chooses one address to the letter (10.1.2.3 does not bring 10.1.2.30); the field keeps the ACLs whose host contains the text.
- Kafka compares addresses, not names: an ACL written with a machine name is filtered as it is written.
- The filter chooses lines, never rights: the rights computed stay those of the cluster, as with the other filters.
- The drawing keeps the filter, and so does the export; the MCP tools `acls` and `open_screen` take `host` (`*` for no limit) and `host_text`.

## Declaring the super users

The brokers usually hide `super.users` and `allow.everyone.if.no.acl.found`. A super administrator can **declare** them to
Koncierge, cluster by cluster, in the **Authorizer** card (**Declare…**, then **Change…**): a list of accounts, and a default
"closed", "open" or "not said". Nothing is written on Kafka; the declaration is kept in Koncierge and in the Journal
(`security.declare`).

- The screen always says "declared by… on…", never "read". The other roles see who declared and when.
- A broker that answers wins: its answer is shown, the declaration stays saved without being cited.
- An empty list means "not said", not "there are none".
- The guards (removing a right Koncierge needs), the previews and the cleanups keep what the brokers say: a declaration never
  lifts a refusal.
- The assistant and the MCP tools `access`, `accounts` and `acls` say "declared" too. The assistant does not declare: it gives the link.

## The equivalent Kafka command

The preview of an ACL, a copy of rights, an account or a quota carries an **Equivalent command** in two tabs: **Koncierge API**, and
**Kafka**, the command to run with the tools of Kafka (`kafka-acls.sh`, `kafka-configs.sh`) under the account of an administrator.

- Run by hand, it goes without the second agreement that the cluster may ask for. The Journal shows an ACL without saying who wrote
  it, and nothing for an account or a quota: the tab says so.
- A password is never written in it: the command reads it from a file to prepare, then to delete.
- No command is given when the preview is blocked.

## What you can do

- Search an account or a topic; ask **Who can?**.
- On a cluster open to security actions: **New ACL…**, **Remove ACLs…**, **New account…**, **Change its secret…**,
  **Remove the account…**, **New quota…**, **Change the limit…**, **Remove a quota…**. The preview says who gains and loses
  rights; a change that would lock out Koncierge is refused, and the first ACL on the cluster is warned of: where what
  has no ACL is open to everyone, it can stop the brokers that `super.users` does not name. A password is shown once.
- [Copy the rights](copy-rights.md) of an account to another, [try a certificate](accounts-by-certificate.md).
- The assistant can prepare an ACL or a copy of rights, never run it.

## Shortcuts

The right column opens **Its rights, one by one**, the topics, the consumer groups, the notes and the journal.

## See also

- [Security and approvals](../../3-configure/security-and-approvals.md)
- [Approvals](../operations/approvals.md)
- [Events](../operations/events.md)
