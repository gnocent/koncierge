# Installer Koncierge

Ce dossier vous mène de rien à un Koncierge qui surveille votre cluster, puis le maintient en marche.

- [requirements.md](requirements.md) : ce qu'il faut côté machine, Kafka et compte.
- [try-without-kafka.md](try-without-kafka.md) : lancer un cluster simulé en deux minutes.
- [lab.md](lab.md) : l'essayer sur trois vrais brokers dans Docker, avec quatre incidents à provoquer.
- [first-run.md](first-run.md) : démarrer avec la configuration d'exemple et se connecter.
- [add-a-cluster.md](add-a-cluster.md) : pointer Koncierge vers votre propre cluster.
- [kafka-commands.md](kafka-commands.md) : les commandes que l'assistant donne à lancer du côté de Kafka.
- [connect.md](connect.md) : chaque façon de se connecter à Kafka (clair, SASL, TLS, mTLS).
- [check.md](check.md) : `koncierge check`, pour voir ce qui est permis avant de lancer.
- [deploy.md](deploy.md) : systemd, Docker et reverse proxy.
- [backup-restore.md](backup-restore.md) : copier la base pendant qu'elle tourne, la restaurer, et passer à une version plus récente.
- [full-disk.md](full-disk.md) : ce qui se passe quand le disque se remplit, et la reprise.

Ensuite : [configurer](../3-configure/README.md) les alertes, le courrier et l'export, puis [utiliser](../4-use/README.md) les écrans.
