# Certificates about to expire

This page answers: how do I get warned before a certificate expires?

An expired certificate breaks nothing while established connections hold: Kafka checks nothing again, and the cut comes at the first restart of a broker. Koncierge reads end dates in advance and makes a problem of them, `cert_expiring`, before the first connection is refused.

## What is read

For each cluster in TLS:

- **Brokers and controllers**: one dedicated TLS handshake per announced broker and per controller, at start and then every hour (no SASL, no Kafka request). The chain is taken even if expired. Ordinary handshakes also note the end date seen.
- **The nearest end date of the whole chain** counts: leaf, intermediates and verified root. When an intermediate ends first, it is the one named.
- **Schema Registry, Kafka Connect, metrics agents**: on their ordinary responses, with no extra request.
- **Local files**: the client certificate (PEM or PKCS12) and the authority files. Koncierge checks their date and size at each topology cycle and reads again only those that changed. A renewed certificate withdraws the problem within one cycle (30 s by default).

The probe presents the client certificate to a server it has not verified yet, which is what lets it read the chain of an mTLS listener.

## The problem

One `cert_expiring` per cluster, with the severity of its worst object: `warn` under 30 days, `severe` under 7 days or once expired. Thresholds are written with a unit; a bare integer is refused.

```yaml
alerts:
  certificates:
    warn: 30d     # 36h, 90m also work
    severe: 7d
```

The home card reads "Certificates: 1 expired, 12 expire within 30 days, the nearest in 6 days", then one line per object, nearest first. It goes through the [alerts](alerts-and-thresholds.md), with the teams and the export.

A cluster that could never be read (closed address, expired broker certificate) still shows the problems that need no topology: collection failure, certificate, unreadable metadata log, Connect unreachable.

## Renewal without restart

- The client certificate (`tls.cert_file` and `key_file`, or `keystore_file`) is read again when a file changes, and presented to the next connections. Open connections keep the old one. An unreadable file or a pair that does not match leaves the old certificate in service, with one warning. Drop the certificate and key in one gesture (write to a neighbouring file, then rename).
- Authority files (`ca_file`, `truststore_file`) are read again when they change.
- At start, a missing or invalid file is a configuration error.

## Authority files

An authority file is a problem only through the authorities that serve (those a server's chain rests on). An old root left in the file during a rotation raises nothing. Until a server has been read, the file is judged on its nearest end date, as a warning at most.

## Check

`koncierge check` prints `certificate` lines and a `server` line for the HTTPS certificate of Koncierge itself, which only `check` reports (also not read: LDAP, exports, the end date of the SMTP certificate, the assistant's model).

## Reading messages when the cluster is unreachable

When a connection is refused (closed address, expired certificate, SASL refused), reading answers `502 cluster_unreachable` with the error text, not an empty list.

## See also

- [Alerts and thresholds](alerts-and-thresholds.md)
- [Connect to a cluster](../2-install/connect.md)
- [Check before you run](../2-install/check.md)
