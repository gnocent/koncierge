# Requirements

This page answers: what do I need before I install?

## Machine

- Linux, with a writable folder for `data_dir` (the history). Count 1 to 2 GiB of memory and, at 100,000 partitions, 13 to 15 GiB of disk
  ([footprint](../1-understand/footprint.md)).
- To build from source: Go 1.27 (the web interface is already built and embedded). Docker is optional.
- A modern browser for the interface.

## Kafka

- Kafka 3.9 or 4.x run by yourself. Compatible brokers (Redpanda, Strimzi, MSK) are expected to work but were not tried.
- The figures come from the Admin API and from a few topics that Koncierge reads ([security and trust](../1-understand/security-and-trust.md)). Koncierge connects to the bootstrap addresses and learns the other brokers from the metadata.

## The Kafka account

Read-only, Koncierge needs these ACLs. A missing one does not stop the rest: Koncierge reads what it can and says so on the home screen.

| To read | ACL |
|---|---|
| Topics, partitions, offsets, latest timestamp | `Describe` on the topics |
| Batches of a topic (on a gesture) | `Read` on the topic |
| Topic configurations | `DescribeConfigs` on the topics |
| Broker configurations | `DescribeConfigs` on the cluster |
| Log dirs, quorum, reassignments | `Describe` on the cluster |
| Groups and their offsets | `Describe` on the groups |
| Exact commits and rebalances (optional) | `Read` on `__consumer_offsets` |
| Dates of the schemas, with a schema registry (optional) | `Read` and `Describe` on `_schemas` |
| A group stopped behind an aborted transaction (optional, automatic) | `Read` on the topic |
| Exact dates from the controllers (optional) | `ClusterAction` and `Describe` on the cluster, on the controllers' listener |
| Follow the changes of ACLs (optional) | `Describe` on the cluster |

**If your brokers let everyone use what has no ACL** (`allow.everyone.if.no.acl.found=true`), an ACL closes what it names to all the
others. The first ACL on the cluster closes it to the brokers too, which stop, and to the account that writes the ACLs: check before that
`super.users` names both. The first one on every topic, or on every consumer group, closes them to your applications.

Writes need their own ACLs, and only when you open them in the cluster configuration. Reading messages needs `Read` on the topics; it is open by default, `messages.enabled: false` closes it.

[Check](check.md) tells which right is missing.

See also: [connect](connect.md), [first run](first-run.md), [security and approvals](../3-configure/security-and-approvals.md).
