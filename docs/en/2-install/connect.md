# Connect to Kafka

This page answers: which security modes does Koncierge support, and how do I write each one?

The mode is set per cluster by `sasl` and `tls`. Passwords and store passwords come from files.

## Plaintext

Neither `sasl` nor `tls`: for a closed network or a test cluster.

## SASL

```yaml
sasl: {mechanism: SCRAM-SHA-512, username: koncierge, password_file: kafka.pw}
```

`mechanism` is `PLAIN`, `SCRAM-SHA-256` or `SCRAM-SHA-512`. Add `tls` to protect the password.

## TLS

```yaml
tls: {enabled: true, ca_file: ca.pem}
```

`ca_file` names a private authority. `skip_hostname_verify: true` keeps the chain check but not the host name.

## mTLS

A client certificate, as PEM files or as PKCS12 stores:

```yaml
tls:
  enabled: true
  ca_file: ca.pem
  cert_file: client.crt
  key_file: client.key
  # or: keystore_file, keystore_password_file, truststore_file, truststore_password_file
```

Without SASL, Kafka knows Koncierge by its certificate name, which Koncierge does not guess: write it in `principal`, as ACLs write it
(`User:CN=koncierge,O=Example`). It is required once `actions.security` is open. A renewed certificate on disk is used by the next
connections, no restart needed.

## Not supported

Kerberos and OAUTHBEARER.

## The same rules for the rest

The Schema Registry, Kafka Connect, the controllers and the agents take their own `tls` and credentials in the same shape
([schema registry](../3-configure/schema-registry.md), [certificates](../3-configure/certificates.md)).

See also: [add a cluster](add-a-cluster.md), [the Kafka commands to copy](kafka-commands.md), [check](check.md), [requirements](requirements.md).
