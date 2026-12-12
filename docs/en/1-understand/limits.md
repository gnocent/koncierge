# Limits

This page answers: what has not been seen on a real fleet, and what Koncierge does not do?

## Not seen on a production cluster

Koncierge was checked on a Docker bench of 12 brokers (Kafka 4.4, KRaft), on a secured mini-bench (SASL, SCRAM, TLS, ACLs; Kafka 3.9 and
4.4), on a fake broker speaking the real protocol and on a simulator of 100,000 partitions. A production broker answers differently from a
bench, so capture times will follow.

- Real brokers were measured up to 75,000 partitions, and only saturated; 100,000 rests on the simulator. The pace of a large placement job is unknown.
- On that saturated bench, from 50,000 partitions, a rebalance or drain plan is refused (409): the other brokers do not confirm the reading in time, and Koncierge computes no plan on a reading it cannot confirm.
- The speed of a rebalance is estimated, not measured.
- Rights computed from ACLs were compared with a real broker for topics; host-restricted ACLs, groups and transactional IDs rest on the simulator.
- Schema Registry and Connect were tried against a few real ones (see below), not against every connector.
- Detectors (stuck groups, rebalances, silent topic) ran on simulators and small benches only.

## What it does not do

- Only the Kafka Admin API is the source of data. Kafka 3.9 and 4.x run by yourself are aimed at. Strimzi, Redpanda and MSK are expected to
  be compatible and were not tried; there is no guarantee elsewhere.
- Kerberos and OAUTHBEARER are not supported ([connect](../2-install/connect.md)).
- `super.users` is hidden from the Admin API, so a security change is judged without knowing who may do anything.
- There are no rights per topic: an operator of a cluster may act on all its topics.
- A change shorter than one capture can escape the journal.
- At a past date, replica sizes are unknown: views give partitions, not bytes.
- Retention by size (`retention.bytes`) is not read for the risk of loss.
- A group that Koncierge cannot see commit (a consumer that never commits) cannot be told from a broken one.

## Ecosystem tried

Confluent Schema Registry and Karapace, Kafka Connect workers with FileStream, MirrorSource and a Debezium connector, Kafka Streams
applications deduced from groups. Apicurio and registries that need a token or client certificate were not tried.

See also: [scale](scale.md), [connect](../2-install/connect.md), [what it does](what-it-does.md).
