# Check before you run

This page answers: what can Koncierge read on my cluster, and what is missing?

```bash
koncierge check -config koncierge.yaml
```

The command writes nothing on Kafka and changes no setting; that of a newer version brings the database to its own schema
([upgrade](backup-restore.md#upgrade)). It reads the configuration as the server composes it, tries what the collection needs for each cluster, says
what answers, what is refused and which ACL is missing, then reads one full cycle and says what it costs. The exit code is 1 when a right is missing
or a target fails.

```text
secure (localhost:29393)
  ok      connection             1 brokers, Kafka v4.4 (181ms)
  ok      topics                 3 topics (0s)
  denied  topic configurations   1 of 3 topics refused, first half-one (30ms)
  one cycle: capture 30ms, offsets 6ms; 32 requests and 11 KiB since the start of this check
  rights missing:
    DescribeConfigs on the topics
```

## What gets its own line

- `ACLs`: whether ACLs can be listed (`ok`, `denied`, or `none` when the cluster has no authorizer).
- A Schema Registry or Kafka Connect, when declared: version, count, failures.
- Agents of metrics: how many answer out of how many.
- `__consumer_offsets`: readable, or `denied` (an optional right; the exit code stays 0).
- Controllers, features of a Kafka 4.x cluster, and the `principal` of a client certificate.
- Certificates: each file and each TLS handshake, with its end date. `warn` under the threshold, `failed` when expired.
- The relay of `alerts.mail`, with no mail sent: `ok` with STARTTLS, `warn` without it, `failed` when it is unreachable or refused (`require_tls`, or a `username` without STARTTLS).
- Each target of an `export:` section: reached and accepted, with no figure sent.

## Useful options

`-cluster id` limits the check to one cluster. With `auth.mode: none` and a non-local listen address, it refuses as `serve` does.

See also: [requirements](requirements.md), [connect](connect.md), [certificates](../3-configure/certificates.md).
