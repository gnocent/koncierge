# The reading of the cluster is incomplete
tags: issue:reading_incomplete, reading incomplete, incomplete reading, lagging broker, broker late, stale metadata, partitions missing, fewer partitions, 409 reading_incomplete, groups_incomplete, preview refused, topics vanished

reading_incomplete (warn, notified like any other problem, once per cluster): the last reading of the topology lists fewer topics or partitions than another broker still holds. The problem carries what is lacking (reading: topics, partitions) and since when, and the other broker that knows them (reading.broker). Without a broker it is the doubt: other brokers are known and none could answer when Koncierge asked them what the cluster holds.

Why: the metadata cannot tell a deleted topic from a topic that the broker which served the reading has not learnt yet; both are absent. A broker that lags behind its peers (restarting, catching up on the metadata log, overloaded, a big creation of topics in flight) serves a reading that looks like a mass deletion. So when a reading lacks topics or partitions of the last complete one, Koncierge asks by name the other brokers (16 at most): if one of them knows the topic, the reading is incomplete; if all of them ignore it, it is a deletion, and nothing is said. At the first reading of a session, which has nothing to compare with, the total of the partitions is compared with the one of another broker.

What it changes while it lasts:
- the cluster is read and recorded as ever, and what the screens show is what was read: counts and lists may be short;
- the actions whose plan is computed on all the partitions or all the groups are refused, in the preview, the execution and the approval of a request, with 409 reading_incomplete: placement.move, placement.drain, placement.replication, placement.rebalance, placement.undo, placement.leaders of the cluster (or that balances the leaders), and offsets.clean. The message says what the reading lacks. The preview reads again before it judges and compares the total of partitions of its reading with two other brokers, so it can refuse while the last collection was good, and also when these two did not answer in time (the message then says that the reading could not be confirmed);
- the actions that name their topic or their groups (a config, a purge, an offsets reset, a produce...) are not refused;
- offsets.clean has one more guard of its own, independent of this problem: when the reading of the groups is incomplete (a coordinator did not answer) the preview is a blocker, groups_incomplete, and the execution is refused (409 plan_blocked).

What to do: wait. The problem ends by itself when a reading agrees with the others, within a cycle or two once the lagging broker has caught up. Look at which broker lags: reading.broker is the one that knows more, the lagging one is the one that serves the reading (the brokers page shows the restarted or overloaded ones, broker_mute and the metadata of the cluster say more). A problem that lasts is a broker that does not catch up: that is the issue to look at, not the problem itself. Nothing needs to be done in Koncierge to accept a deletion: a topic that every broker asked ignores is a deletion, and the problem ends.

Limits:
- the second opinion on the topics a reading lacks comes from the other brokers (16 at most), and the preview of an action on the whole cluster also compares its total of partitions with two other brokers: if all the brokers asked lag together, the reading passes as complete;
- a cluster with a single reachable broker has no second opinion: the reading is never said incomplete;
- the simulator has no second opinion either;
- the history keeps what an incomplete reading says: the topics it lacks are recorded as deleted and created again when the reading is complete (false topic_deleted and topic_created events).
