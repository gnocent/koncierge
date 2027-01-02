# Security and approvals

This page answers: how do I open ACL, account and quota changes, and ask for a second operator's agreement?

## Reading is open

The [Security](../4-use/organization/security.md) screen of a cluster has three tabs: **ACLs** (by resource, by account or by team), **Accounts** (SCRAM passwords and certificates, never a secret) and **Quotas**. Rights are computed the way Kafka's standard authorizer does: a denial wins, `*` and prefixes cover resources. What Koncierge cannot know (`super.users`, `allow.everyone.if.no.acl.found`) it says, never guesses; a super administrator may declare it. Changes to ACLs are followed and appear in the journal (`acl_added`, `acl_removed`), "by Koncierge" or "outside Koncierge".

## Changes are closed by default

```yaml
clusters:
  - id: prod
    actions:
      enabled: true
      security: true
      approval: [destructive, security]
```

Without `actions.security: true` the preview and the execution answer 403 `security_actions_disabled`. Changes take the road of every action: a preview that writes nothing, a confirmation that runs what the preview showed, the journal.

- **ACLs**: exact entries, the recipe of a producer or a consumer, or the copy of the rights of another account. The preview lists what will be written and what each principal gains and loses.
- **SCRAM accounts**: create, new password, remove. Koncierge makes the password and the execution gives it once; it is kept nowhere and the assistant never sees it.
- **Quotas**: `producer_byte_rate`, `consumer_byte_rate`, `request_percentage`, `controller_mutation_rate`, and `connection_creation_rate` for an address.

A change that takes a right from the account Koncierge signs in with is refused. For a cluster reached by a client certificate, set `principal` on the cluster: without it the guard sees only broad losses.

## ACLs for Koncierge

| To | ACL |
|---|---|
| List ACLs, SCRAM accounts | `Describe` on the cluster |
| Create or delete ACLs, change accounts | `Alter` on the cluster |
| List quotas / set or remove one | `DescribeConfigs` / `AlterConfigs` on the cluster |
| Say which name a listener gives a certificate | `DescribeConfigs` on the cluster |
| Purge / copy a topic | `Delete` / `Create` on the topic |
| Replay: read the source / write the target | `Read` / `Write` on the topic |

## Approvals

`actions.approval` lists families (`all` for every one), and needs `actions.enabled: true`. An action of a listed family is not run by its author: the button becomes "Submit for approval" (optional reason of 200 characters), and another operator approves or refuses.

| Family | Actions |
|---|---|
| `topics` | create, configure, add partitions, delete, purge, copy |
| `messages` | produce, replay |
| `offsets` | reset, align, delete, clean, restore, transfer |
| `placement` | reassign, empty a broker, replication factor, leaders, rebalance |
| `security` | ACLs, SCRAM accounts, quotas |
| `ecosystem` | schemas, connectors, tasks |
| `destructive` | actions that ask to type a name again |

- The approver is an operator of the cluster and not the author (403 `approval_own`). A request is decided once.
- The approver sees the preview computed again now; what is approved is that preview (409 `plan_stale` if the cluster moved).
- States: Pending, Running, Executed, Failed or to check, Refused, Withdrawn, Expired (24 h without a decision).
- A SCRAM request keeps only the derivative, erased as soon as the request leaves Pending. A cluster with a single operator lets requests expire; with `auth.mode: none` none can be approved.

## OIDC sign-in

With `auth.mode: oidc` people sign in through an identity provider and their roles come from its groups: settings, Keycloak example, rescue account and limits are on [OIDC sign-in](oidc-sign-in.md).

## Redirects

Clients that carry credentials (Kafka Connect, Schema Registry, Elasticsearch, MCP servers, alert comments, transcription, the assistant's model, Prometheus reading) follow a redirect only to the same origin (http to https on the same host is allowed, never https to http), 5 hops at most.

## See also

- [YAML and database](yaml-and-database.md)
- [Masking](masking.md)
- [Reference: REST API](../reference/rest-api.md)
