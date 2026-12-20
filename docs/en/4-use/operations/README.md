# Operations

The Operations menu answers: what is going wrong, what happened, what is being done to the cluster, and who agreed to it.

| Screen | It answers |
|---|---|
| [Alerts](alerts.md) | Which problems are open now, and what to do about them? |
| [Events](events.md) | What happened on the cluster, in order? |
| [Operations](operations.md) | Which maintenance is declared or running, and how did it go? |
| [Replays](replays.md) | Which replays of a topic range are running, paused or done? |
| [Cleanup](cleanup.md) | Which topics and groups no longer serve? Read on the screen, by MCP and by the API. |
| [Approvals](approvals.md) | Which requests wait for a second operator? |
| [Journal](journal.md) | Who did what on this cluster? |

Replays and Approvals appear only when the cluster is open to actions; Approvals only when it asks for a second operator;
the Journal only when the cluster is operated from Koncierge.

Every screen follows the date of the time bar (see [time travel](../time-travel.md)), except Alerts, Replays and Approvals,
which follow the present, and the Journal, which lists every action.

## See also

- [Configuration checks](config-checks.md)
- [Organization](../organization/README.md)
- [Alerts and thresholds](../../3-configure/alerts-and-thresholds.md)
- [Journeys](../../5-journeys/README.md)
