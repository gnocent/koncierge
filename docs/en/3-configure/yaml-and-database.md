# YAML and database

This page answers: where do I set what, and how do I change a setting safely?

## The file is the bootstrap

Only two sections are always read from the YAML file:

- `server`: listen address, TLS of the server, `data_dir`, `secrets_dir`.
- `auth`: mode (`none`, `local`, `ldap`, `oidc`), sessions, `super_admins`.

Changing them needs a restart.

## The database owns the rest

These sections are imported once, at the first start over a file that holds them, as version 1:
`clusters`, `teams`, `masking`, `alerts`, `assistant`, `export` and the directory (`auth.ldap`).
After that, a change made to them in the file is ignored, with a warning in the log at each start.
A section that writes a secret inline stays in the file (read only on the screen) until it is cleaned.
Secrets always come from files (`*_file`), never from the YAML text.

## The Settings screen

`/settings` is open to super administrators only. Sections: Clusters, Teams, Masking, Alerts, Directory, Assistant, Export, then a read-only "Bootstrap" block. Each has a Form tab and a "YAML (expert)" tab, and a "See the diff" step that shows the difference before anything is written.

- What a form does not carry (rules and events of the alerts, PKCS12, collection, retention, families...) is kept and sent back to the YAML tab.
- A form writes the YAML of its section again and loses its comments.

## Versions

Each save is a whole new version: who, when, from where (`ui`, `import`, `rollback`, `migration`), which sections, an optional comment of 500 characters. The history is never rewritten: a rollback saves a copy of an old version as a new one, validated again by the running program.

- A save names the version it worked from; if another was saved meanwhile it is a 409 `version_conflict` and nothing is overwritten.
- Export and import (`GET /api/v1/settings/export`, 1 MiB at most) are all or nothing, with a `dry_run` first.

## What applies when

| Applies hot, at saving | Applies at the next restart |
|---|---|
| `teams`, `masking`, and in `alerts`: `min_duration`, `saturation_days`, `disk_target`, `abandoned_days`, `producer_silent`, `partitioning`, `future_timestamp`, `notify`, `rules`, `events`, `shipped`, `procedures` | `alerts.webhook`, `mail`, `exclude`, `certificates`; `clusters`, `assistant`, `export`, `auth.ldap` |

A banner "restart requested" asks for the restart; there is no button. If the version in force no longer passes validation at start, Koncierge goes back through the versions a start confirmed, newest first, and says which it refused.

## What asks to be confirmed

A change that takes a guard away answers 409 `confirm_weaker` with the list of what changes: any change of `masking`, an approval family removed, `actions.enabled`, `actions.produce` or `actions.security` opened, `ldap://` without TLS, a certificate not verified.
What could send a secret elsewhere (a new address, a weaker transport, a new secret file) also asks for the super administrator's current password. A new `*_file` must sit under `server.secrets_dir`.

## The directory and the rescue account

A change of `auth.ldap` is taken only with a successful test (bind, search, sign-in of a real person, groups). If the directory is wrong, the local account `admin` signs in with `KONCIERGE_BOOTSTRAP_PASSWORD`, only when the server was restarted with that variable set. The bind password file of the candidate must be the one of the running configuration or a file no other key refers to (otherwise `ldap_bind_file_foreign`), so that no other secret goes to a candidate host. The answer gives the step and an error class (`timeout`, `refused`, `dns`, `tls`, `ldap_<code>`, `other`); the raw error goes to the server log, and the audit keeps the host and the file name.

## Repair mode

`koncierge serve -settings-from-yaml` takes the file as the whole configuration over an installation never migrated; over a database that holds versions it takes only the bootstrap.

## See also

- [Reference: configuration](../reference/configuration.md)
- [Backup and restore](../2-install/backup-restore.md)
- [Security and approvals](security-and-approvals.md)
