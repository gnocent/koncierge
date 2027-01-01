# Comment ça marche

Cette page répond à : qu'est-ce qui tourne quand Koncierge tourne, et d'où vient ce que je vois ?

Koncierge est un seul binaire. Il contient le collecteur, le stockage local, l'API REST, l'interface web et l'accès MCP pour les
assistants. Rien d'autre n'est à installer.

```mermaid
flowchart LR
    K1[Cluster Kafka A] --> C
    K2[Cluster Kafka B] --> C
    subgraph Koncierge
        C[Collecteur] --> S[(Stockage local)]
        S --> API[API REST]
        API --> UI[Interface web]
        S --> MCP[Accès MCP]
        S --> X[Export]
    end
    UI --> P[Personnes]
    MCP --> A[Assistants]
    X --> O[Pile d'observabilité]
```

## Le collecteur

Le collecteur lit chaque cluster par l'Admin API de Kafka, à son propre rythme : la topologie (brokers, topics, partitions,
configurations, log dirs) toutes les 30 secondes par défaut, les offsets des groupes toutes les 15 secondes. Il peut aussi lire
`__consumer_offsets` pour avoir les dates exactes des commits, le journal de métadonnées des contrôleurs, les messages après la position d'un consumer group qui semble bloqué
([sécurité et confiance](security-and-trust.md)) et les agents de métriques qu'un cluster déclare.
Il se retire de lui-même quand un broker ralentit ([empreinte](footprint.md)).

## Le stockage local

Chaque lecture est écrite dans une base locale (SQLite) dans `data_dir` : un fichier par semaine et par cluster, plus un pour
les comptes, les réglages et la piste d'audit. L'historique est gardé 15 jours par défaut.

## L'interface lit la collecte, jamais le cluster

Un écran est dessiné depuis le stockage. Un cluster qui ne répond pas ne fige pas une page : l'écran montre la dernière lecture et dit
quel âge elle a. Comme le stockage garde le passé, chaque vue a sa date dans son adresse, et la barre de temps rejoue 15 jours.

## Les accès

- **Interface web** : le seul client de l'API REST.
- **API REST** : en JSON, décrite en OpenAPI ([référence](../reference/rest-api.md)).
- **MCP** : un serveur sur `/mcp` pour l'assistant que vos équipes utilisent déjà ([outils](../reference/mcp-tools.md)).
- **Export** : les chiffres et le journal envoyés vers votre pile d'observabilité, désactivé par défaut
  ([export](../3-configure/observability-export.md)).
- **`/metrics`** : l'état de Koncierge lui-même, au format Prometheus.

## Les gestes

Un changement (réinitialiser des offsets, déplacer des réplicas, créer un topic) n'est jamais un simple clic : un aperçu, une confirmation, puis une trace dans le journal. Les écritures sont
fermées tant que la configuration d'un cluster ne les ouvre pas.

Voir aussi : [collecte et historique](collection.md), [ce que ça fait](what-it-does.md), [empreinte](footprint.md), [premier démarrage](../2-install/first-run.md).
