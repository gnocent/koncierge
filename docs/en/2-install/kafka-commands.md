# The Kafka commands to copy

This page answers: what does the assistant that adds a cluster give me to run on the side of Kafka?

The assistant never asks for an administrator account: for what is done on the side of Kafka it gives the command, already filled with your
addresses, your account and your files.

- **Security**, with a SCRAM account: **Create this account with the tools of Kafka** (`kafka-configs.sh`, 8,192 iterations).
- **Security**, when the connection fails: **Redo this test without Koncierge**, a file `client.properties` and
  `kafka-broker-api-versions.sh`, to run from the machine of Koncierge. Same refusal: the account, the certificate or the network is at
  fault, and the screen says which when it can. If it passes, it is the configuration of Koncierge.
- **Rights**, when some are missing: the `kafka-acls.sh` commands that grant them, and them only. A new account sees no topic and no
  consumer group: Kafka answers an empty list, not a refusal. Those rights, **not proved**, have their command too, unless nothing
  shows that the account lacks any (a super user, a cluster without an authorizer). Reading the content of
  the messages stands apart: Koncierge does not need it. Careful if your brokers let everyone use what has no ACL
  (`allow.everyone.if.no.acl.found=true`): a command on every topic, or on every consumer group, closes them to the other accounts.
- **Metrics**: install the jmx_exporter (port 9404 by default) or Jolokia (8778) on a broker. Jolokia needs an access file that allows
  reading only, from the machine of Koncierge only; without it, whoever reaches this port can change the broker. Jolokia 2 needs Java 17
  or later; with an older Java, take 1.7.2.

A password is never written in a command: it reads it from a file that you prepare, to delete afterwards.

See also: [add a cluster](add-a-cluster.md), [connect](connect.md), [requirements](requirements.md), [the equivalent Kafka command of a change](../4-use/organization/security.md).
