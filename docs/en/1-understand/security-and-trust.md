# Security and trust

This page answers: what can Koncierge write on my cluster, who can sign in, where does it send data, and how was it
checked?

## What Koncierge reads

The Admin API of Kafka: topics, partitions, offsets, groups, configurations, log dirs, ACLs. Message contents are shown only on a gesture of a user, with the `Read` ACL, and masked by your [rules](../3-configure/masking.md). The minimal ACLs are in [requirements](../2-install/requirements.md).

Two readings are automatic. When a consumer group seems blocked, Koncierge fetches the messages after its position, about 6 MiB a partition and twenty partitions at each cycle at most, up to the first one that the group could be given, to learn whether an aborted transaction explains it: it keeps and shows nothing of them. Without `Read` on the topic, or with `messages.enabled: false` on the cluster, it fetches nothing and the group stays said blocked. And it follows internal topics, which hold no message of yours: `__consumer_offsets` (`collect.consumer_offsets: false` stops it), `_schemas` if you declare a schema registry (`schema_registry.history_topic: ""` stops it), and `__cluster_metadata` if you declare `controller`.

## What it can write

Nothing, by default. Changes are closed per cluster: `clusters[].actions.enabled` is `false` until you set it. Two
more guards stay closed on top of it: `actions.security` (ACLs, SCRAM accounts, quotas) and `actions.produce` (writing
messages). `actions.approval` asks for a second operator. Only the operator role can act. These are all the actions in
the code:

| Family | Actions |
|---|---|
| Topics | `topic.create` `topic.config` `topic.partitions` `topic.delete` `topic.purge` `topic.copy` |
| Messages | `message.produce` (needs `actions.produce`) `topic.replay` |
| Offsets | `offsets.reset` `offsets.align` `offsets.delete` `offsets.clean` |
| | `offsets.restore` `offsets.transfer` `offsets.skip` |
| Groups | `group.delete` `group.remove_member` |
| Placement | `placement.move` `placement.drain` `placement.replication` `placement.leaders` `placement.rebalance` |
| | `placement.undo` `placement.cancel` `placement.retry` `placement.unthrottle` |
| ACLs, accounts, quotas | `acl.create` `acl.delete` `scram.upsert` `scram.delete` `quota.set` `quota.delete` |
| Schemas | `schema.compat` `schema.register` `schema.delete` (the registry only) |
| Connect | `connector.create` `connector.config` `connector.delete` `connector.pause` `connector.resume` |
| | `connector.stop` `connector.restart` `connector.offsets` `connector.bulk` `connector.log` `task.restart` |

Every action shows a preview that writes nothing, asks for a confirmation that runs what the preview showed, and
leaves a trace in the [journal](../4-use/operations/journal.md) and the [audit](../4-use/audit.md). An action of a
family listed in `actions.approval` waits for [another operator](../4-use/operations/approvals.md). Details: [security
and approvals](../3-configure/security-and-approvals.md).

Koncierge also writes down what it refuses: a request without a session, from another site, without its anti-CSRF token, a sign-in slowed down after too many attempts, and an action above the person's role. Each is an `auth.denied` line with its reason, shown by the Refusals filter of the [audit](../4-use/audit.md). A known person's refusal is written once per route, cluster and reason every 10 minutes; an anonymous one once per address and reason every 10 minutes, 60 lines an hour at most, and the next anonymous line says how many were left out.

## Who can sign in

`auth.mode` is `none`, `local` (accounts in Koncierge), `ldap` (a directory, groups give the roles) or `oidc` (an identity
provider, groups give the roles too: [OIDC sign-in](../3-configure/oidc-sign-in.md)). Roles: reader
and operator, per cluster; the super administrator alone reaches the settings ([first run](../2-install/first-run.md)).

Without authentication, Koncierge refuses to start unless it listens on `127.0.0.1` (or `::1`, `localhost`). Elsewhere
you must set `auth.allow_unauthenticated_network: true`, and it warns. With authentication but no `server.tls` outside
a loopback address, it warns that passwords travel in clear.

## Where it connects

Only to what you configure: your Kafka clusters, Connect workers, schema registries, metrics agents, the directory
(LDAP), the identity provider (OIDC), exports (OTLP, Elasticsearch), mail, webhooks and the assistant's model. Nothing else.

No telemetry, no update check, no font or script loaded from a third party.

## The assistant

Off by default. It talks to any service compatible with the OpenAI API: a company gateway, a model hosted by you or
run locally, or a public service. The project tested it through OpenRouter with several models, and with a local model
on a processor alone ([trial](../4-use/assistant-local-model.md)). It sends topology, names and figures; never message
contents, never passwords. It runs no action on a cluster: it prepares a plan that you confirm yourself. It writes only
your [personal dashboard](../4-use/dashboard.md), each write of which can be undone, and the comment it adds to a
confirmed alert. See [assistant](../4-use/assistant.md). Dictation sends the sound to your transcription server only
([dictation](../4-use/voice-dictation.md)). The optional [voice of the server](../4-use/read-aloud.md) receives the sentences to read, one by one; Koncierge keeps the last sounds in memory, never the text.

## How it is verified

Koncierge is written with an AI, under the direction and verification of a human: specification, framing, acceptance.
Before each version, about 5,000 end-to-end tests of the interface and a Go suite with race detection are played.
Version 0.34 was checked on a Docker bench of 12 brokers and on a secured mini-bench (SASL, SCRAM, TLS, ACLs). A
simulator stands for large clusters. The code that writes to a cluster got a separate review, by an AI that had not
written it; not every line was read by a human. Limits: it is a beta, and it has never run on a production cluster
([limits](limits.md), and the disclaimer of the [README](../../../README.md)).

## See also

- [Security and approvals](../3-configure/security-and-approvals.md)
- [Masking](../3-configure/masking.md)
- [Limits](limits.md)
