# Contrôler avant de lancer

Cette page répond à : que peut lire Koncierge sur mon cluster, et que manque-t-il ?

```bash
koncierge check -config koncierge.yaml
```

La commande n'écrit rien sur Kafka et ne change aucun réglage ; celle d'une version plus récente amène la base à son propre schéma ([mise à
jour](backup-restore.md#mise-à-jour)). Elle lit la configuration comme le serveur la compose, essaie ce dont la collecte a besoin pour chaque cluster,
dit ce qui répond, ce qui est refusé et quelle ACL manque, puis lit un cycle complet et dit ce qu'il coûte. Le code de sortie est 1 quand un droit
manque ou qu'une cible échoue.

```text
secure (localhost:29393)
  ok      connection             1 brokers, Kafka v4.4 (181ms)
  ok      topics                 3 topics (0s)
  denied  topic configurations   1 of 3 topics refused, first half-one (30ms)
  one cycle: capture 30ms, offsets 6ms; 32 requests and 11 KiB since the start of this check
  rights missing:
    DescribeConfigs on the topics
```

## Ce qui a sa propre ligne

- `ACLs` : si les ACL peuvent être listées (`ok`, `denied`, ou `none` quand le cluster n'a pas d'autorisateur).
- Un Schema Registry ou un Kafka Connect, quand il est déclaré : version, nombre, échecs.
- Les agents de métriques : combien répondent sur combien.
- `__consumer_offsets` : lisible, ou `denied` (un droit facultatif ; le code de sortie reste 0).
- Les contrôleurs, les features d'un cluster Kafka 4.x et le `principal` d'un certificat client.
- Les certificats : chaque fichier et chaque poignée de main TLS, avec sa date de fin. `warn` sous le seuil, `failed` si expiré.
- Le relais de `alerts.mail`, sans courrier envoyé : `ok` avec STARTTLS, `warn` sans lui, `failed` s'il est injoignable ou refusé (`require_tls`, ou un `username` sans STARTTLS).
- Chaque cible d'une section `export:` : atteinte et acceptée, sans qu'aucun chiffre soit envoyé.

## Options utiles

`-cluster id` limite le contrôle à un cluster. Avec `auth.mode: none` et une adresse d'écoute non locale, il refuse comme le fait `serve`.

Voir aussi : [prérequis](requirements.md), [connexion](connect.md), [certificats](../3-configure/certificates.md).
