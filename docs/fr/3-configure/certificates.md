# Certificats sur le point d'expirer

Cette page répond à : comment être prévenu avant qu'un certificat n'expire ?

Un certificat expiré ne casse rien tant que les connexions établies tiennent : Kafka ne vérifie plus rien, et la coupure vient au premier redémarrage d'un broker. Koncierge lit les dates de fin à l'avance et en fait un problème, `cert_expiring`, avant que la première connexion ne soit refusée.

## Ce qui est lu

Pour chaque cluster en TLS :

- **Brokers et contrôleurs** : une poignée de main TLS dédiée par broker annoncé et par contrôleur, au démarrage puis toutes les heures (pas de SASL, pas de requête Kafka). La chaîne est prise même expirée. Les poignées de main ordinaires notent aussi la date de fin vue.
- **La date de fin la plus proche de toute la chaîne** compte : feuille, intermédiaires et racine vérifiée. Quand un intermédiaire finit le premier, c'est lui qui est nommé.
- **Schema Registry, Kafka Connect, agents de métriques** : sur leurs réponses ordinaires, sans requête en plus.
- **Fichiers locaux** : le certificat client (PEM ou PKCS12) et les fichiers d'autorités. Koncierge vérifie leur date et leur taille à chaque cycle de topologie et ne relit que ceux qui ont changé. Un certificat renouvelé retire le problème en un cycle (30 s par défaut).

La sonde présente le certificat client à un serveur qu'elle n'a pas encore vérifié, ce qui lui permet de lire la chaîne d'un listener mTLS.

## Le problème

Un `cert_expiring` par cluster, avec la gravité de son pire objet : `warn` sous 30 jours, `severe` sous 7 jours ou une fois expiré. Les seuils s'écrivent avec une unité ; un entier seul est refusé.

```yaml
alerts:
  certificates:
    warn: 30d     # 36h, 90m marchent aussi
    severe: 7d
```

La carte de l'accueil dit « Certificats : 1 expiré, 12 expirent dans 30 jours, le plus proche dans 6 jours », puis une ligne par objet, le plus proche d'abord. Il passe par les [alertes](alerts-and-thresholds.md), avec les équipes et l'export.

Un cluster qui n'a jamais pu être lu (adresse fermée, certificat de broker expiré) montre quand même les problèmes qui n'ont pas besoin de la topologie : échec de collecte, certificat, journal de métadonnées illisible, Connect injoignable.

## Renouvellement sans redémarrage

- Le certificat client (`tls.cert_file` et `key_file`, ou `keystore_file`) est relu quand un fichier change, et présenté aux connexions suivantes. Les connexions ouvertes gardent l'ancien. Un fichier illisible ou une paire qui ne correspond pas laisse l'ancien certificat en service, avec un seul avertissement. Déposez certificat et clé d'un seul geste (écrire dans un fichier voisin, puis renommer).
- Les fichiers d'autorités (`ca_file`, `truststore_file`) sont relus quand ils changent.
- Au démarrage, un fichier absent ou invalide est une erreur de configuration.

## Fichiers d'autorités

Un fichier d'autorités n'est un problème que par les autorités qui servent (celles sur lesquelles repose la chaîne d'un serveur). Une vieille racine laissée dans le fichier pendant une rotation ne lève rien. Tant qu'un serveur n'a pas été lu, le fichier est jugé sur sa date de fin la plus proche, en avertissement au plus.

## Vérifier

`koncierge check` affiche des lignes `certificate` et une ligne `server` pour le certificat HTTPS de Koncierge lui-même, que seul `check` signale (ne sont pas lus non plus : LDAP, exports, la date de fin du certificat SMTP, le modèle de l'assistant).

## Lire des messages quand le cluster est injoignable

Quand une connexion est refusée (adresse fermée, certificat expiré, SASL refusé), la lecture répond `502 cluster_unreachable` avec le texte de l'erreur, pas une liste vide.

## Voir aussi

- [Alertes et seuils](alerts-and-thresholds.md)
- [Se connecter à un cluster](../2-install/connect.md)
- [Vérifier avant de lancer](../2-install/check.md)
