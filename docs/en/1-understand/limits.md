# Limits

This page answers: what has not been seen on a real fleet, and what Koncierge does not do?

## Not seen on a production cluster

Koncierge was checked on a Docker bench of 12 brokers (Kafka 4.4, KRaft), on a secured mini-bench (SASL, SCRAM, TLS, ACLs; Kafka 3.9 and
4.4), on a fake broker speaking the real protocol and on a simulator of 100,000 partitions. A production broker answers differently from a
bench, so capture times will follow.

- Real brokers were measured up to 100,080 partitions, but saturated: 12 brokers on a single machine, one CPU each. There is no measure at that size on brokers with room to spare ([scale](scale.md)). The pace of a large placement job is unknown.
- On that saturated bench, from 50,000 partitions, a rebalance or drain plan was refused (409): the other brokers did not confirm the reading in time. The time they are given now follows the last reading, 20 s per broker at most; if that reading took more than 35 s, the plan may still be refused. This has not been measured again on the bench. Without a confirmation, Koncierge still computes no plan.
- The speed of a rebalance is estimated, not measured.
- Rights computed from ACLs were compared with a real broker for topics; host-restricted ACLs, groups and transactional IDs rest on the simulator.
- The name a listener gives a certificate was compared with the one Java computes, and with real brokers (3.9 and 4.4) for a few certificates only. The Kafka commands to copy were run on the same brokers.
- Schema Registry and Connect were tried against a few real ones (see below), not against every connector.
- Detectors (stuck groups, rebalances, silent topic) ran on simulators and small benches only.

## What it does not do

- The figures come from the Kafka Admin API and from a few topics that Koncierge reads ([security and trust](security-and-trust.md)). Kafka 3.9 and 4.x run by yourself are aimed at. Strimzi, Redpanda and MSK are expected to
  be compatible and were not tried; there is no guarantee elsewhere.
- Kerberos and OAUTHBEARER are not supported ([connect](../2-install/connect.md)).
- `super.users` is hidden from the Admin API, so a security change is judged without knowing who may do anything. A super administrator can declare that list in Koncierge ([security](../4-use/organization/security.md)): the screens and the assistant show it, with who declared it and when, but no guard, preview or cleanup ever relies on it.
- A certificate account is only called "never given" when Koncierge reads every listener and none can give it. A SASL listener that accepts anything but SCRAM may give any name: nothing is then called so. The same goes for a `principal.builder.class` of your own, or for controllers of their own that listen on anything but `PLAINTEXT`. A stopped broker that no longer carries any replica is invisible: if it alone gives a name, that name may be called so wrongly, and copying its rights is safer than removing them.
- There are no rights per topic: an operator of a cluster may act on all its topics.
- A change shorter than one capture can escape the journal.
- At a past date, replica sizes are unknown: views give partitions, not bytes.
- A lag whose age is known is judged for every consumer group, from 80% of the retention. The purge by size, and that of a lag whose age is not known, is projected for the 50 groups nearest to the purge, 6 hours ahead at most. A topic that its size purges fewer than three times a day has no deadline by size.
- A topic that Koncierge no longer has the right to see is not said deleted: it stays open in the history.
- A group that Koncierge cannot see commit (a consumer that never commits) cannot be told from a broken one.
- A reading served by a broker that lags is read again from other brokers when a leader epoch goes back. A lag that touches the ISR alone, with no leader epoch changed in the cluster, is not seen: Kafka answers only the epoch of the leader.
- A consumer group that reads in `read_uncommitted` (the default of Kafka) does receive the messages of an aborted transaction. When it stops right before them and nothing else follows, Koncierge no longer calls it blocked until the next committed message. Kafka does not say which setting a consumer group uses. Behind a long stretch of aborted messages, the group stays said blocked until Koncierge has read it, 6 MiB a partition at each cycle: a producer that aborts faster is never caught up.

## Ecosystem tried

Confluent Schema Registry and Karapace, Kafka Connect workers with FileStream, MirrorSource and a Debezium connector, Kafka Streams
applications deduced from groups. Apicurio and registries that need a token or client certificate were not tried.

See also: [scale](scale.md), [connect](../2-install/connect.md), [what it does](what-it-does.md).
