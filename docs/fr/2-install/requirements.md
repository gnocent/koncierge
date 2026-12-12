# Prérequis

Cette page répond à : de quoi ai-je besoin avant d'installer ?

## Machine

- Linux, avec un dossier inscriptible pour `data_dir` (l'historique). Comptez 1 à 2 Gio de mémoire et, à 100 000 partitions, 13 à 15 Gio de disque
  ([empreinte](../1-understand/footprint.md)).
- Pour compiler depuis les sources : Go 1.27 (l'interface web est déjà construite et embarquée). Docker est facultatif.
- Un navigateur récent pour l'interface.

## Kafka

- Kafka 3.9 ou 4.x exploité par vous-même. Les brokers compatibles (Redpanda, Strimzi, MSK) devraient fonctionner mais n'ont pas été essayés.
- L'Admin API est la seule source de données. Koncierge se connecte aux adresses bootstrap et découvre les autres brokers par les métadonnées.

## Le compte Kafka

En lecture seule, Koncierge a besoin de ces ACL. Une ACL manquante n'arrête pas le reste : Koncierge lit ce qu'il peut et le dit sur l'écran d'accueil.

| Pour lire | ACL |
|---|---|
| Topics, partitions, offsets, dernier horodatage | `Describe` sur les topics |
| Lots d'un topic (sur un geste) | `Read` sur le topic |
| Configurations des topics | `DescribeConfigs` sur les topics |
| Configurations des brokers | `DescribeConfigs` sur le cluster |
| Log dirs, quorum, réassignations | `Describe` sur le cluster |
| Groupes et leurs offsets | `Describe` sur les groupes |
| Commits et rééquilibrages exacts (facultatif) | `Read` sur `__consumer_offsets` |
| Dates exactes depuis les contrôleurs (facultatif) | `ClusterAction` et `Describe` sur le cluster, sur le listener des contrôleurs |
| Suivre les changements d'ACL (facultatif) | `Describe` sur le cluster |

Les écritures et la lecture des messages demandent leurs propres ACL, et seulement quand vous les ouvrez dans la configuration du cluster.

Le [contrôle](check.md) dit quel droit manque.

Voir aussi : [connexion](connect.md), [premier démarrage](first-run.md), [sécurité et approbations](../3-configure/security-and-approvals.md).
