# Approvals

This page answers: what will this request change, and can I accept it?

## What it shows

On a cluster set up for it, some families of actions are not run by whoever launches them: they become a request. The menu
counter shows the requests you can decide. At the top, what waits for your decision; the requests are ranked **By deadline**,
**By kind** or **By requester**, or as a **Table**, and are also found by state: waiting, running, done, failed or to check, refused,
withdrawn, expired (24 h without a decision).

The chosen request shows the preview computed again on a fresh reading, and says when it changed since the request. You
approve the preview as it is now: if the cluster moved again, Koncierge refuses and says so.

## What you can do

- **Approve and run** (a destructive action asks you to type the name again) or **Refuse** with a reason the author reads. You
  cannot approve your own request.
- **Withdraw my request**.

With an alert channel, the request and its decision are sent to it; without one, the approver only sees it here. An approved
request that Kafka did not answer is listed with the failed ones, marked to check: it may have run. Without an authentication mode, nobody can approve.

## See also

- [Security and approvals](../../3-configure/security-and-approvals.md)
- [Replays](replays.md)
- [Security](../organization/security.md)
