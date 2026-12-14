# A broker is down

Who and when: a broker, a host or a rack stops answering.

1. Open [Alerts](../4-use/operations/alerts.md): the root alert, with the alerts it coincides with listed under it.
2. Open [Racks and brokers](../4-use/physical/overview.md): which broker, host and rack, and the partitions
   without a leader.
3. Open [Events](../4-use/operations/events.md): since when, and what else changed.
4. Open [Compare two dates](../4-use/physical/compare.md): before and after the loss, leaders and replicas.
5. If the stop was planned, follow it in [Operations](../4-use/operations/operations.md).

## On the lab

The [Docker lab](../2-install/lab.md) replays this on real brokers. `bash lab/scenario.sh broker-down` stops broker 2: the problem `broker_lost` rises within 30 seconds. `broker-back` restarts it.

## See also

- [On-call](on-call.md)
- [Rebalance](rebalance.md)
- [Reassignments](../4-use/physical/reassignments.md)
