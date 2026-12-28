# Référence de la configuration

Cette page répond à : où chaque option du fichier de configuration est-elle décrite ?

Deux fichiers montrent la configuration, à la racine du dépôt :

- `koncierge.example.yaml` est celui dont partir : l'amorce (`server`, `auth`) et un cluster simulé. Il démarre tel quel.
- `koncierge.reference.yaml` contient chaque section et chaque option, avec un commentaire par clé. C'est un catalogue, pas un fichier de départ : copiez le bloc
  dont vous avez besoin.

## Comment la référence est organisée

| Section | Ce qu'elle contient |
|---|---|
| `server` | adresse d'écoute, TLS du serveur, `data_dir`, `secrets_dir` (le seul dossier où peuvent se trouver les fichiers de secrets ; vide, c'est `<data_dir>/secrets`, créé en 0700 au démarrage), `metrics_token_file` (fichier du jeton exigé par `/metrics`, qui y ajoute alors l'état de Kafka) |
| `auth` | mode (`none`, `local`, `ldap`, `oidc`), sessions, `super_admins`, l'annuaire (`ldap`), le fournisseur d'identité (`oidc` : `issuer`, `client_id`, `client_secret_file`, `redirect_url`, `ca_file`, `scopes`, `username_claim`, `groups_claim`, `operator_groups`, `reader_groups` ; voir [Connexion OIDC](../3-configure/oidc-sign-in.md)) |
| `alerts` | durée minimale, jours de saturation, cible de disque, topics silencieux, canaux de notification, certificats, vos propres règles, procédures |
| `teams` | propriétaires de topics, de groupes et de principals, par nom |
| `export` | cibles OTLP et Elasticsearch |
| `assistant` | le point d'accès et les modèles du panneau de discussion, MCP, dictée vocale (`transcription`), voix du serveur pour la lecture à voix haute (`speech` : `url`, `model`, `voice`, `voices`, `api_key_file`) |
| `masking` | champs masqués dans les messages |
| `clusters` | par cluster : `bootstrap`, `sasl`, `tls`, `principal`, `hosts`, `controller`, `schema_registry`, `connect`, `metrics`, `families`, `collect`, `retention`, `access`, `actions`, `messages` |

## Amorce ou base

Seules `server` et `auth` sont toujours lues dans le fichier. Les autres sections sont importées une fois au premier démarrage dans la base, où elles
se modifient sur l'écran Réglages, par versions avec leurs différences ([YAML et base](../3-configure/yaml-and-database.md)).
`koncierge serve -settings-from-yaml` est le mode de réparation.

## Secrets

Aucun secret n'est écrit dans une configuration. Chacun vient d'un fichier nommé par une clé `*_file`, lisible par Koncierge seul.

Voir aussi : [YAML et base](../3-configure/yaml-and-database.md), [ajouter un cluster](../2-install/add-a-cluster.md), [API REST](rest-api.md).
