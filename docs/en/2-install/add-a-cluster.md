# Add a cluster

This page answers: how do I point Koncierge at my own Kafka?

## The assistant

For super administrators only. With no cluster at all, the home offers two doors: **Try with a simulated cluster** (one click, nothing to
install) or **Connect my cluster** (5 steps, about 5 minutes). Afterwards, **+ Add** in Settings › Clusters opens the same assistant. Each
step checks from the Koncierge server, element by element, and gives the cause when something fails.

1. **Addresses**: one or two broker addresses (`host:port`, the ones your applications use); **Test** says for each whether it answers. One
   reachable address is enough to go on.
2. **Security**: None, TLS, TLS + certificate (mTLS) or SASL. You give the paths of the files (authority, certificate, key, password);
   Koncierge reads them, shows their validity, then connects and lists the brokers joined, with their rack.
3. **Rights**: what Koncierge can read (topics, groups and lag, settings, ACLs, sizes on disk and, optionally, the messages). The test reads
   no message. Read-only is enough; a missing right turns off one screen, and **Grant the missing rights** gives the command.
4. **Metrics**: optional. JMX (jmx_exporter) or Jolokia, with the port of the agents; without them, the broker load screens stay empty.
   **Skip** to come back later.
5. **Name**: the name of the cluster; the identifier is drawn from it (no accents, unique).

For what is done on the side of Kafka (the account, its rights, the agents of the metrics, a connection that fails), each step gives the
command to copy, already filled: [the Kafka commands to copy](kafka-commands.md).

### Adding, then restarting

**Add and start collecting** writes the configuration then restarts Koncierge; the page comes back by itself (checked every 2 s, for 60 s) and
collection starts. The restart is refused while a move or a replay is running. On Windows, Koncierge cannot restart by itself: restart it by
hand, the cluster is already saved.

### The secrets folder

Koncierge only reads secret files from `server.secrets_dir`, by default `<data folder>/secrets`, created with mode 0700. Put your
certificates and your Kafka password there before the assistant: a file outside this folder is refused, and no secret is ever pasted into the
screen. When the cluster names a new secret file, the summary asks for your current Koncierge password (used once, never stored).

The assistant is also reachable through MCP: see [`add_cluster`](../reference/mcp-tools.md).

## With the YAML file

To change or remove a cluster, or to work without the interface, here is the manual equivalent.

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

Then `koncierge serve`. In Settings › Clusters, **Edit** changes a cluster and the YAML editor changes several; these saves are read at the next
restart ([yaml and database](../3-configure/yaml-and-database.md)).

See also: [connect](connect.md), [check](check.md), [requirements](requirements.md).
