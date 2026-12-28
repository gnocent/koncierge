# Consumer lag, delay and the problems of groups
tags: issue:stopped_with_lag, issue:growing_lag, issue:group_late, issue:retention_risk, issue:group_stuck, lag, delay, late, behind, consumer group, slow consumer, retention, catch up, why is this group late

Lag is the number of messages a group still has to read: the end offset of each partition minus the group's committed position, added up. Two quantities say it in time, and they are not the same. The age of the oldest unread message ("Âge du plus ancien non lu" in the French screens, "Age of the oldest unread" in English) is how long ago that message was produced; Koncierge brackets it between two bounds (behind_s_at_least, behind_s_at_most) from its history, rather than inventing a precise figure. The estimated catch-up ("Rattrapage estimé", "Estimated catch-up"; delay_s) is the lag divided by the rate the group reads: the time it would take to read everything at that rate. A group that reads nothing has an age but no catch-up.

Problems:
- stopped_with_lag: no active member and messages waiting. The consumers are down, or the group is a leftover.
- growing_lag: the group reads slower than the producers write; its lag grows reading after reading.
- group_late: the group reads, its lag does not grow, but its oldest unread message is more than 5 minutes old. Either it is catching up, and drain_s says when, or it reads at the pace of the producers and will stay late.
- group_stuck: the group has members, messages are waiting, and the position of a partition they hold has not moved for longer than the window of the group (5 minutes, or twice the usual interval between its commits when that is longer). The consumers are alive and may even commit, but the same offset again: a processing wedged on a message, a dead lock, a call that never returns. It replaces growing_lag for that group, and it is raised even when the lag does not grow (nothing is produced). Each group says how many of its partitions are frozen out of those its members hold, and since when; some partitions frozen and the others moving is a partition-level problem (one poison message, one member stuck). Koncierge says it only once it has seen the group advance twice (after its own start, or after an offset reset it made, it waits): "indeterminate" until then. Without the stream of __consumer_offsets the unit is the topic, and a partition frozen in a topic whose others move is not seen.
- retention_risk: the oldest unread message nears the end of the topic's retention, or is gone already: messages will be, or were, lost to this group.

Why a group is late, in order of likelihood:
1. Its members are gone or fewer (group_detail: members, state Empty).
2. It rebalances often (state PreparingRebalance, events): members time out (max.poll.interval.ms), crash or scale.
3. It reads slower than produced: the processing is slow; more members help only up to one per partition.
4. A few partitions hold the lag (partitions_most_behind): a hot key, or one member stuck.
5. The production jumped (history topic_rate).

Remedies: for group_stuck, find the member that holds the frozen partitions (group_detail: members, assigned partitions), read its logs and thread dump, look at the message at its position (Messages screen) for a poison message, then restart that member; skipping the message is a reset of that partition. Otherwise restart or scale the consumers; add partitions to read in parallel (topic.partitions, keys then move); as a last resort skip messages with a reset of offsets (offsets.reset to latest or a date), which loses what is skipped. Check with group_detail, history (group_lag, group_delay), events.
