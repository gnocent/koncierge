# A group falls behind

Who and when: an alert says a consumer group lags, is stuck or rebalances in a loop.

1. Open [Alerts](../4-use/operations/alerts.md): read the diagnosis of the group alert.
2. Open [Consumer groups](../4-use/consumption/groups.md) and the group: state, members, lag by partition.
3. Check whether a broker was involved in [Events](../4-use/operations/events.md) around the start.
4. Compare the group with an earlier date ([time travel](../4-use/time-travel.md)) to see when it began.
5. If the retention may take unread data, plan the fix from the group page and read the preview.

## On the lab

The [Docker lab](../2-install/lab.md) replays this on real brokers. `bash lab/scenario.sh group-stalls` stops the `billing` consumer while the producer goes on: the problem `stopped_with_lag` rises within a minute. `group-recovers` restarts it.

## See also

- [On-call](on-call.md)
- [Flow](../4-use/consumption/flow.md)
- [App team](app-team.md)
