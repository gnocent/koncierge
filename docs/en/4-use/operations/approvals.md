# Approvals

This page answers: which actions wait for a second operator, and what was decided?

## What it shows

On a cluster configured for it, some families of actions are not run by whoever starts them: they become a request.
The counter of the menu shows the pending requests you can decide. Views: **Deadlines**, **By kind and requester**,
**Table**. Filters: kind, requester, nature, destructive.

States: Pending, Running, Executed, Failed, Refused, Withdrawn, Expired (24 h without a decision).

## How to read it

A request shows two previews: the one made at request time, and the one computed again now on a fresh reading. A banner
says when they differ. What is approved is the preview of now: if the cluster moved, Koncierge refuses and says so. The plan of a request stays found by its fingerprint for 24 h, even after other previews.

## What you can do

- Approve (the action runs under your name; a destructive one asks you to type the name again) or refuse with a reason
  the author reads. You cannot approve your own request.
- Withdraw your own request.

Nothing notifies a request: the approver sees it here. With no authentication mode, nobody can approve.

## See also

- [Security and approvals](../../3-configure/security-and-approvals.md)
- [Replays](replays.md)
- [Security](../organization/security.md)
