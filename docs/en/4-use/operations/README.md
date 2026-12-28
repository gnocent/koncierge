# Operations

The Operations menu answers: what is going wrong, what happened, what is being done to the cluster, and who agreed to it.

| Screen | It answers |
|---|---|
| [Alerts](alerts.md) | What is ringing, and who is on it? |
| [Events](events.md) | What happened on the cluster? |
| [Operations](operations.md) | Which maintenance is running, and which interventions took place? |
| [Replays](replays.md) | Where does the copy of a topic to another stand? |
| [Cleanup](cleanup.md) | What no longer serves, and what holds it back? |
| [Approvals](approvals.md) | Which requests wait for a second operator? |
| [Checks](config-checks.md) | Which configuration differs from the rest of the cluster? |
| [Journal](journal.md) | What was done on this cluster? |

Replays appears only when the cluster is open to actions; Approvals only if you operate a cluster that asks for a second
operator; the Journal only if you operate it.

Events, Operations and Journal follow the date of the time bar (see [time travel](../time-travel.md)). Alerts, Replays,
Cleanup, Approvals and Checks are read at the present.

## See also

- [Organization](../organization/README.md)
- [Alerts and thresholds](../../3-configure/alerts-and-thresholds.md)
- [Journeys](../../5-journeys/README.md)
