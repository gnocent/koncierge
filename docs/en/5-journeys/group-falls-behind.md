# A group falls behind

Who and when: an alert says a consumer group lags, is stuck or rebalances in a loop.

1. Open [Alerts](../4-use/operations/alerts.md): choose the consumer group's alert and unfold **Diagnosis and remedy**.
2. Open [Consumer groups](../4-use/consumption/groups.md) then its sheet: **Lag** and **Members** tabs.
3. Check in [Events](../4-use/operations/events.md) around the start whether a broker was involved.
4. Show an older date with the [time strip](../4-use/time-travel.md) to see when it began.
5. If retention may take unread data away, plan the fix from the sheet and read the preview.

## On the lab

The [Docker lab](../2-install/lab.md) replays this on real brokers. `bash lab/scenario.sh group-stalls` stops the `billing` consumer while the producer goes on: the problem `stopped_with_lag` rises within a minute. `group-recovers` restarts it.

## See also

- [On-call](on-call.md)
- [Flow](../4-use/consumption/flow.md)
- [App team](app-team.md)
