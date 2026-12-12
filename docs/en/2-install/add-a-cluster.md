# Add a cluster

This page answers: how do I point Koncierge at my own Kafka?

Copy `koncierge.example.yaml` to `koncierge.yaml`, remove the `sim:` cluster, and write yours:

```yaml
clusters:
  - id: prod
    name: Production
    environment: production
    bootstrap: [kafka-1.example:9093, kafka-2.example:9093, kafka-3.example:9093]
    sasl: {mechanism: SCRAM-SHA-512, username: koncierge, password_file: kafka.pw}
    tls: {enabled: true, ca_file: ca.pem}
```

`id` is the stable name in addresses; `environment` (production, backup, preproduction, qualification, integration, development) orders
the screens so that what needs attention comes first. How to authenticate is in [connect](connect.md).

## No secret in the file

Every secret comes from a file named by a `*_file` key (`kafka.pw`, `registry.pw`, `ldap-bind.pw`, `smtp.pw`...), readable by Koncierge
only. Git ignores `koncierge.yaml` and the usual secret files.

## Other keys of a cluster

The same block can declare, when you have them: `hosts` (how brokers map to machines), `controller`, `schema_registry`, `connect`,
`metrics` (agents), `families` of topics, `collect` intervals, `retention`, `access` (roles per cluster) and `actions`
(what may be written). The reference file lists each one: [configuration](../reference/configuration.md).

## Before you start

```bash
koncierge check -config koncierge.yaml
```

Then `koncierge serve`. A cluster added later goes through the Settings screen (Clusters, "Add a cluster"), and is read at the next restart
([yaml and database](../3-configure/yaml-and-database.md)).

See also: [connect](connect.md), [check](check.md), [requirements](requirements.md).
