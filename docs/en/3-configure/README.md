# 3. Configure

This folder covers what you set once Koncierge runs: where each setting lives, then one page per area (alerts, export, security, masking, teams, ecosystem, agents, certificates).

Start with [yaml-and-database](yaml-and-database.md): it tells you which file or screen to use for everything else.

| Page | It answers |
|---|---|
| [yaml-and-database](yaml-and-database.md) | What stays in the YAML file, what lives in the database, how versions and rollback work. |
| [alerts-and-thresholds](alerts-and-thresholds.md) | How are problems notified, and how do I write my own thresholds? |
| [thresholds-catalogue](thresholds-catalogue.md) | Which metrics can a threshold use, and how do I combine or compare them? |
| [journal-alerts](journal-alerts.md) | How do I get one notification when something happens (topic deleted, ACL changed)? |
| [mail](mail.md) | How do I write and send a mail to a team from what the screen shows? |
| [export](export.md) | How do I download a list as CSV or JSON? |
| [observability-export](observability-export.md) | How do I push metrics and events to an OTLP endpoint or Elasticsearch? |
| [security-and-approvals](security-and-approvals.md) | How do I open ACL, account and quota changes, and ask for a second operator's agreement? |
| [oidc-sign-in](oidc-sign-in.md) | How do people sign in through an identity provider, and what are the limits? |
| [masking](masking.md) | How do I hide fields of messages, and who is exempted? |
| [teams-and-catalogue](teams-and-catalogue.md) | How do I say who owns a topic or a group, and describe topics? |
| [schema-registry](schema-registry.md) | How do I connect a registry, and what can Koncierge do with it? |
| [kafka-connect](kafka-connect.md) | How do I connect Kafka Connect, and what can I do with connectors? |
| [broker-host-metrics](broker-host-metrics.md) | How do I read the internal metrics of brokers and machines? |
| [certificates](certificates.md) | How do I get warned before a certificate expires? |

## See also

- [Install](../2-install/README.md) for the first start and the connection to a cluster.
- [Use](../4-use/README.md) for the screens that these settings feed.
- [Reference: configuration](../reference/configuration.md) for every option.
