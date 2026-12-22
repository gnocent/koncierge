# First run

This page answers: how do I start Koncierge with the example configuration and sign in?

`koncierge.example.yaml` starts as is, on a simulated cluster, without Kafka.

```bash
koncierge check -config koncierge.example.yaml
koncierge serve -config koncierge.example.yaml
```

It listens on `127.0.0.1:8090` in `local` mode. The first operator is `admin`; its password comes from the environment variable
`KONCIERGE_BOOTSTRAP_PASSWORD` at the first start. Open the address and sign in. With no cluster configured, the home offers the assistant [add a cluster](add-a-cluster.md): a simulated cluster in one click, or your own.

## The commands

| Command | What it does |
|---|---|
| `koncierge serve` | starts the API and the interface |
| `koncierge check` | says what each cluster allows, writes nothing |
| `koncierge backup <folder>` | copies the database while running |
| `koncierge user add\|role\|passwd\|revoke\|list` | manages local accounts |
| `koncierge version` | prints the version |

Add a local account with its password in `KONCIERGE_PASSWORD` (or on stdin):

```bash
koncierge user add alice -role reader -cluster prod=operator
```

## Authentication modes

- `none`: for a trial; everyone is an operator, and a super administrator when Koncierge listens on a local address. Koncierge refuses to start when the listen address is not local (`127.0.0.1`, `::1`,
  `localhost`), unless `auth.allow_unauthenticated_network: true`, which starts with a warning.
- `local`: accounts in Koncierge's database.
- `ldap`: a directory; groups give the roles.

There are two roles, reader and operator. Above them the super administrator, named in `auth.super_admins`, alone reaches the
settings. Over anything but a loopback address, set `server.tls`: without it, passwords travel in clear.

## The file is the bootstrap

Only `server` and `auth` are always read from the file. The other sections (clusters, teams, masking, alerts, assistant, export) are
imported once at the first start, then live in the database and are edited on the Settings screen
([yaml and database](../3-configure/yaml-and-database.md)).

See also: [add a cluster](add-a-cluster.md), [check](check.md), [deploy](deploy.md).
