# Ajouter un cluster

Cette page répond à : comment pointer Koncierge vers mon propre Kafka ?

Copiez `koncierge.example.yaml` en `koncierge.yaml`, retirez le cluster `sim:`, et écrivez le vôtre :

```yaml
clusters:
  - id: prod
    name: Production
    environment: production
    bootstrap: [kafka-1.example:9093, kafka-2.example:9093, kafka-3.example:9093]
    sasl: {mechanism: SCRAM-SHA-512, username: koncierge, password_file: kafka.pw}
    tls: {enabled: true, ca_file: ca.pem}
```

`id` est le nom stable dans les adresses ; `environment` (production, backup, preproduction, qualification, integration, development) ordonne
les écrans pour que ce qui demande de l'attention vienne en premier. La façon de s'authentifier est dans la [connexion](connect.md).

## Aucun secret dans le fichier

Tout secret vient d'un fichier nommé par une clé `*_file` (`kafka.pw`, `registry.pw`, `ldap-bind.pw`, `smtp.pw`…), lisible par Koncierge
seul. Git ignore `koncierge.yaml` et les fichiers de secrets usuels.

## Autres clés d'un cluster

Le même bloc peut déclarer, si vous les avez : `hosts` (la correspondance entre brokers et machines), `controller`, `schema_registry`, `connect`,
`metrics` (agents), `families` de topics, intervalles `collect`, `retention`, `access` (rôles par cluster) et `actions`
(ce qui peut être écrit). Le fichier de référence les liste toutes : [configuration](../reference/configuration.md).

## Avant de commencer

```bash
koncierge check -config koncierge.yaml
```

Puis `koncierge serve`. Un cluster ajouté plus tard passe par l'écran Réglages (Clusters, « Ajouter un cluster ») et est lu au prochain redémarrage
([YAML et base](../3-configure/yaml-and-database.md)).

Voir aussi : [connexion](connect.md), [contrôle](check.md), [prérequis](requirements.md).
