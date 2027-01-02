# Install Koncierge

This folder takes you from nothing to a Koncierge that watches your cluster, then keeps it running.

- [requirements.md](requirements.md): what the machine, Kafka and the account need.
- [try-without-kafka.md](try-without-kafka.md): run a simulated cluster in two minutes.
- [lab.md](lab.md): try it on three real brokers in Docker, with four incidents to cause.
- [first-run.md](first-run.md): start with the example configuration and sign in.
- [add-a-cluster.md](add-a-cluster.md): point Koncierge at your own cluster.
- [kafka-commands.md](kafka-commands.md): the commands that the assistant gives to run on the side of Kafka.
- [connect.md](connect.md): each way of connecting to Kafka (plaintext, SASL, TLS, mTLS).
- [check.md](check.md): `koncierge check`, to see what is allowed before you run.
- [deploy.md](deploy.md): systemd, Docker and a reverse proxy.
- [backup-restore.md](backup-restore.md): copy the database while it runs, restore it, and move to a newer version.
- [full-disk.md](full-disk.md): what happens when the disk fills, and how it recovers.

After this: [configure](../3-configure/README.md) alerts, mail and export, then [use](../4-use/README.md) the screens.
