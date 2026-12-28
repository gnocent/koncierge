# Configuration reference

This page answers: where is every option of the configuration file described?

Two files show the configuration, at the root of the repository:

- `koncierge.example.yaml` is the one to start from: the bootstrap (`server`, `auth`) and one simulated cluster. It starts as is.
- `koncierge.reference.yaml` holds every section and option, with a comment per key. It is a catalogue, not a file to start: copy the block
  you need.

## How the reference is organised

| Section | What it holds |
|---|---|
| `server` | listen address, TLS of the server, `data_dir`, `secrets_dir` (the one folder that the files of secrets may be under; empty, it is `<data_dir>/secrets`, created with the mode 0700 at start), `metrics_token_file` (the file of the token that `/metrics` requires; it then adds the state of Kafka) |
| `auth` | mode (`none`, `local`, `ldap`, `oidc`), sessions, `super_admins`, the directory (`ldap`), the identity provider (`oidc`: `issuer`, `client_id`, `client_secret_file`, `redirect_url`, `ca_file`, `scopes`, `username_claim`, `groups_claim`, `operator_groups`, `reader_groups`; see [OIDC sign-in](../3-configure/oidc-sign-in.md)) |
| `alerts` | minimum duration, saturation days, disk target, silent topics, notification channels, certificates, rules of your own, procedures |
| `teams` | owners of topics, groups and principals by name |
| `export` | OTLP and Elasticsearch targets |
| `assistant` | the chat panel's endpoint and models, MCP, voice dictation (`transcription`), voice of the server for the read-aloud (`speech`: `url`, `model`, `voice`, `voices`, `api_key_file`) |
| `masking` | fields masked in messages |
| `clusters` | per cluster: `bootstrap`, `sasl`, `tls`, `principal`, `hosts`, `controller`, `schema_registry`, `connect`, `metrics`, `families`, `collect`, `retention`, `access`, `actions`, `messages` |

## Bootstrap or database

Only `server` and `auth` are always read from the file. The other sections are imported once at the first start into the database, where they
are edited on the Settings screen, in versions with their differences ([yaml and database](../3-configure/yaml-and-database.md)).
`koncierge serve -settings-from-yaml` is the repair mode.

## Secrets

No secret is written in a configuration. Each comes from a file named by a `*_file` key, readable by Koncierge only.

See also: [yaml and database](../3-configure/yaml-and-database.md), [add a cluster](../2-install/add-a-cluster.md), [REST API](rest-api.md).
