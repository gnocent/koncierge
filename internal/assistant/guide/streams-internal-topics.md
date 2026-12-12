# Internal topics of a Kafka Streams application
tags: issue:streams_single_copy, issue:streams_not_compacted, issue:streams_not_purged, kafka streams, changelog, repartition, internal topic, state store, orphan

An application of Kafka Streams keeps state in changelog topics (one per store) and passes records between its steps in repartition topics. Koncierge deduces the applications from the consumer groups and the names of the topics; a deduction that is not certain is said "supposed" and is not checked.

Three checks, only for a certain application, each one a problem of the overview, info and not notified by default (alerts.exclude):
- streams_single_copy: a changelog with one copy of its partitions. Only that gesture is prepared (replication to 3 copies), with a preview and an approval.
- streams_not_compacted: a changelog whose cleanup.policy has no compact. The right value depends on the type of the store (with or without a window), which is not readable: look at the topic and decide with the team.
- streams_not_purged: a repartition whose start has not moved for 24 hours while its end advanced by more than 1 GiB. Look whether the application is stopped and whether it has the Delete right on the topic. It is a fact seen, not a cause.

Topics left behind by an old topology are not counted in the state, the drawing, the checks or the lag once they are judged abandoned (changes seen, nothing written for 7 days). "No write since" is told apart from "abandoned": without a change of topology seen, nothing is ever said abandoned.

To look at the applications themselves: the tool streams_apps lists them (machines now and count of before, lag, state kept, the orphans with the reason when nothing can be judged) and streams_app gives one in full (machines, state by store with its step sure or supposed, restorations retained or not with their reason, estimates, changes of topology, topics left behind, checks). A time to come back is given only from a retained restoration; without one it is unknown, never 0.
