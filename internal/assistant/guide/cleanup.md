# Cleanup: topics and groups that no longer serve
tags: cleanup, clean up, forgotten topic, unused topic, never written, empty topic, idle topic, no members, unused group, candidates, never_written, empty, idle, no_members, idle_days

cleanup_candidates lists what probably no longer serves, from the collection alone (nothing is asked of the cluster). Only the topics of the users are judged, never the internal ones, and a topic whose last write or content is not known is not listed rather than guessed (a topic whose size alone is unknown is listed without bytes).

Reasons for a topic: never_written (no message was ever written), empty (messages were written, none is kept: the retention erased them), idle (the last write is idle_days old or more; with the messages that remain), no_reader (written within the delay, but no group reads it). For a group: no_members (no member and no commit for idle_days or more). A group that has members is never listed. A reader that uses no consumer group (manual assignment, Flink, Spark) is invisible to Koncierge: a no_reader topic may well be read, so confirm it with the owner before any deletion.

The dates are those that Koncierge saw since it watches the cluster: when that is shorter than idle_days, a topic or group not seen active is left out, and a candidate without date says since_at_least_days instead. idle_days is 30 by default, from 1 to 365. The totals give the count, the partitions and the bytes (known sizes only) by reason.

A candidate is a hint: a batch, an archive or a topic kept for replay can be quiet for good reasons, and the owner decides. Koncierge deletes nothing here. Before proposing to delete, check with topic_detail or group_detail (readers, rates, last activity) and the team that owns it.
