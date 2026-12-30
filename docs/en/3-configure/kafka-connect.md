# Kafka Connect

This page answers: how do I connect Kafka Connect, and what can I do with connectors?

A cluster declares one or several Connect clusters under `connect:`: a name, the addresses of the workers (any worker answers for its whole cluster; tried in turn, 10 s per call), and the authentication and TLS options of the registry. The state is read every 30 s. The topics of a connector are asked when it is first seen, then every 5 minutes.

## The Connect screen

- Connectors with kind (source or sink), class, state, tasks and workers, error and trace, topics. Filters on state, topic, group and name.
- A sink is linked to its group `connect-<name>` and to its topics, whose pages name the connectors in turn.
- Configurations show secrets masked: names holding `password`, `passphrase`, `secret`, `token`, `credential`, `jaas`, `user.info`, or a private, API, account or keystore key, or ending in `authorization` or `signature`; the password of every address, even in a list; and the secrets written inside other values or in a trace (`name=value`, a header, a private key, or the very value of a secret of the connector). Connect gives its secrets in clear to whoever asks: this masking keeps them out of Koncierge's answers, database, journal, notifications and assistant. A `${...}` reference is not a secret. A secret quoted in a rare form can still escape the mask: prefer these references in your configurations.
- A secret setting whose name says nothing (`source.cluster.foo`) is declared in `secret_settings`, on the Connect cluster: exact names, case ignored. Its value is then masked everywhere, like the others.

  ```yaml
  connect:
    - name: main
      urls: [https://connect1.example:8083]
      secret_settings: [source.cluster.foo]
  ```

## What is wrong

A connector or task in the state FAILED is a problem `connector_failed` (warning) with the start of its trace. A Connect that does not answer is `connect_unreachable` (information). Both go through the [alerts](alerts-and-thresholds.md). A connector is `RUNNING` only when it and all its tasks are.

## History

Connect keeps only the last state, so Koncierge compares each reading with the one before and writes the changes to the journal, with their author: a person through Koncierge, "outside Koncierge", or "unknown". Events: `connector.failed`, `connector.recovered`, `connector.created`, `connector.deleted`, `connector.config_changed` (keys only, secrets never compared), `connector.state_changed` and `connect.gap`. A restart has its result: held for 30 minutes, relapsed, or still under observation. The History view shows a frieze of state, the lag of the sink, and a sentence summing it up. What is not known is hatched, never filled in.

## Actions

Operators of a cluster with `actions.enabled` can pause, resume, restart (alone, with all tasks, or with failed tasks only) and stop connectors, and restart a task. Each goes through preview, confirmation and the journal, and belongs to the `ecosystem` approval family.

- **Stop** (Connect 3.5 and later) frees the tasks; configuration and offsets stay.
- **Offsets** (Connect 3.6 and later): a source's offsets are shown and changed once the connector is stopped. A sink's offsets are the positions of its group.
- **In bulk**: up to 200 connectors of one Connect cluster (restart failed tasks, pause, resume, stop), one approval for the whole, each connector read again just before its turn.
- **Create, edit, delete**: the plugin's own validation is run in the preview and each error is shown on its field. Deletion is also `destructive`.
- **Probable causes**: the trace of a failed task is compared with twelve patterns (unreadable message, incompatible schema, missing topic, rights, timeout...). It is a lead, never a certainty.

## Health, inventory, recurrences

The workers panel shows each worker's tasks and health (Connect 3.9 and later). The rejects queue of a sink counts its dead letter topic over 24 hours. The inventory flags internal topics and risky configurations, only on what was read ("not verified" otherwise). The recurrence map shows by weekday and hour when a connector fails.

## Temporary log level

An operator can raise the level of one Connect logger for 5, 15, 30 or 60 minutes, through the usual road. At the deadline Koncierge puts the original level back by itself, the one write it makes without a click; the preview announces it. A level changed by someone else is never overwritten.

## Driven elsewhere

In the Connect cluster settings, `repository` says that a repository drives the connectors (gestures may be overwritten at the next synchronisation); `none` says nothing. "Copy the configuration" gives the JSON with secrets masked.

## See also

- [Alerts and thresholds](alerts-and-thresholds.md)
- [Security and approvals](security-and-approvals.md)
- [Schema Registry](schema-registry.md)
