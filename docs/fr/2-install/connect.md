# Se connecter à Kafka

Cette page répond à : quels modes de sécurité Koncierge prend-il en charge, et comment écrire chacun ?

Le mode se règle par cluster avec `sasl` et `tls`. Les mots de passe, y compris ceux des magasins, viennent de fichiers.

## Clair

Ni `sasl` ni `tls` : pour un réseau fermé ou un cluster de test.

## SASL

```yaml
sasl: {mechanism: SCRAM-SHA-512, username: koncierge, password_file: kafka.pw}
```

`mechanism` vaut `PLAIN`, `SCRAM-SHA-256` ou `SCRAM-SHA-512`. Ajoutez `tls` pour protéger le mot de passe.

## TLS

```yaml
tls: {enabled: true, ca_file: ca.pem}
```

`ca_file` désigne une autorité privée. `skip_hostname_verify: true` garde la vérification de la chaîne mais pas celle du nom d'hôte.

## mTLS

Un certificat client, en fichiers PEM ou en magasins PKCS12 :

```yaml
tls:
  enabled: true
  ca_file: ca.pem
  cert_file: client.crt
  key_file: client.key
  # or: keystore_file, keystore_password_file, truststore_file, truststore_password_file
```

Sans SASL, Kafka connaît Koncierge par le nom de son certificat, que Koncierge ne devine pas : écrivez-le dans `principal`, comme les ACL l'écrivent
(`User:CN=koncierge,O=Example`). Il est obligatoire dès que `actions.security` est ouvert. Un certificat renouvelé sur le disque est utilisé par les
connexions suivantes, sans redémarrage.

## Non pris en charge

Kerberos et OAUTHBEARER.

## Les mêmes règles pour le reste

Le Schema Registry, Kafka Connect, les contrôleurs et les agents ont leur propre `tls` et leurs identifiants, de la même forme
([schema registry](../3-configure/schema-registry.md), [certificats](../3-configure/certificates.md)).

Voir aussi : [ajouter un cluster](add-a-cluster.md), [les commandes Kafka à copier](kafka-commands.md), [contrôle](check.md), [prérequis](requirements.md).
