# Certificates that end: cert_expiring
tags: issue:cert_expiring, certificate, certificates, certificat, tls, expiry, expired, expires, expire, renew, renewal, x509, authority, truststore, keystore, mtls, client certificate, alerts.certificates

Koncierge reads when the certificates it depends on end, and says so before the day: a connection that fails the day a certificate ends is hard to tell from a network fault.
- cert_expiring: one problem for a cluster, whatever the number of certificates. It is a warning when the nearest certificate ends within alerts.certificates.warn (30 days by default), severe within alerts.certificates.severe (7 days by default) or once it has ended. Both are written with a unit (30d, 36h, 90m), never a bare number.
- The objects are sorted by their end, the nearest first. Each has its source: a broker or a controller (the certificate its listener presents, read by a handshake alone, every hour), the Schema Registry, Kafka Connect, a metrics agent (read on their ordinary answers), the client certificate that Koncierge presents (client), or a file of authorities it trusts (authority). Several sources of one kind that end at the same minute make one line ("36 brokers, same end on ...").
- The certificate of a chain that ends first is named: when it is an intermediate or the root, not the leaf, the line says so (a renewed leaf does not help if the intermediate above it ends first).

What to do, by source:
- Broker or controller: renew the certificate of the listener (a rolling restart of the brokers); Koncierge reads the new end within the hour.
- Client certificate of Koncierge: replace the file (PEM or PKCS12). Koncierge reads it again at the next connection, without a restart.
- File of authorities: replace it before it ends. Koncierge reads these files again only when it restarts.
- Schema Registry, Kafka Connect, metrics agent: renew the https certificate of the service; Koncierge sees the new one at its next answer.

A certificate that has ended is the likely reason of a failing collection (collection_failed says "x509: certificate has expired") and of a message read that is refused with cluster_unreachable. The certificate https of Koncierge itself (server.tls.cert_file) is not a problem of the home screen: koncierge check tells it. In the alerts, the problem is notified like any other once it lasts.
