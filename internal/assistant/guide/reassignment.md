# Reassignments: moves of replicas, throttle, pause
tags: issue:reassignment, issue:move_paused, action:placement.move, action:placement.drain, action:placement.undo, action:placement.retry, action:placement.cancel, action:placement.unthrottle, reassignment, move, drain, throttle, pause, resume, cancel, undo, decommission

A reassignment changes which brokers hold the replicas of partitions. The data is copied to the new brokers, then the old copies are dropped. Koncierge runs it as a job, in lots, with a throttle (bytes per second) so that the copy does not starve the clients, and follows it on the Reassignments screen.

- placement.move: say what leaves (partitions, from which brokers) and where it may go; Koncierge puts each leaving copy on the least loaded broker allowed, keeping the rack rule. The other copies stay.
- placement.drain: every replica of a broker leaves, to the others; the broker stays up, stopping it is the operator's job afterwards (decommission).
- placement.undo: brings every partition a job moved back where it was; the data is copied again.
- placement.retry: runs again the partitions a job failed, as a new ordinary job (pause, throttle and undo as any job).
- placement.cancel: cancels reassignments that another tool started (those that no job of Koncierge accounts for); what was copied is lost, and a partition whose only in-sync replicas are the arriving ones is left alone, because cancelling would need an unclean leader election.
- placement.unthrottle: removes the throttles of replication that another tool left on topics and brokers; a value set as the default of the cluster is not touched.

A job pauses by itself (move_paused) when a broker it needs is lost or a partition falls under min ISR: no new lot goes and the throttle stays on. Resume or cancel it from the Reassignments screen once the cause is gone.

reassignment (info): replicas are moving now. Duration: the bytes to copy divided by the throttle. Read in Koncierge: moves (state, progress, throttle).
