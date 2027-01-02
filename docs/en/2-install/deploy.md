# Deploy

This page answers: how do I run Koncierge as a service?

## systemd

`deploy/koncierge.service` runs under an ephemeral user in a sandbox; its header gives the steps. It is not installed for you. It needs
systemd 247 or later (`LoadCredential`).

```bash
install -m 0755 koncierge /usr/local/bin/koncierge
install -d -m 0700 /etc/koncierge
install -m 0600 koncierge.yaml /etc/koncierge/koncierge.yaml
install -m 0644 koncierge.service /etc/systemd/system/koncierge.service
systemctl daemon-reload && systemctl enable --now koncierge
```

In local authentication, put `KONCIERGE_BOOTSTRAP_PASSWORD=...` in `/etc/koncierge/koncierge.env` (mode 0600).

## Docker

The image holds the binary only. Mount your configuration and a volume for the data.

```bash
docker build -t koncierge .
docker run -p 8090:8090 \
  -v ./koncierge.yaml:/etc/koncierge/koncierge.yaml:ro \
  -v koncierge-data:/var/lib/koncierge koncierge
```

The configuration must listen on `0.0.0.0` (`server.listen: 0.0.0.0:8090`), which is not local: ask for `auth.mode: local`, `ldap` or `oidc`,
else the container stops at start (unless `auth.allow_unauthenticated_network: true`, for a closed network).

The image declares a health check: every 10 seconds Docker runs `koncierge healthcheck`, which reads `server.listen` and
`server.tls` in `/etc/koncierge/koncierge.yaml` and calls `/healthz` on the loopback. `docker ps` shows `healthy` within
about 20 seconds, and Compose can wait for it (`up --wait`, `depends_on` with `condition: service_healthy`). When the
configuration is mounted elsewhere, redefine the check in its exec form (the image has no shell, so `--health-cmd`
of `docker run`, which goes through one, does not work), for instance in Compose:

```yaml
healthcheck:
  test: ["CMD", "/koncierge", "healthcheck", "-config", "/config/koncierge.yaml"]
```

`-url https://host:8090` in place of `-config` probes a given address.

## Health and metrics

`GET /healthz` says the process lives and stays 200 while a cluster is down; `koncierge healthcheck -config koncierge.yaml`
asks it from the command line and exits with 0 or 1. The state of a cluster is in
`GET /api/v1/clusters/{id}/summary`. `GET /metrics` needs no session and names the clusters. Keep it to the
monitoring network, or protect it with a token: `server.metrics_token_file` gives the path of a file, and the page then answers `401`
without `Authorization: Bearer <token>`. With a token it also gives the state of Kafka: see
[export to observability](../3-configure/observability-export.md).

## Behind a reverse proxy

Pass the original `Host` header (nginx: `proxy_set_header Host $host;`): Koncierge compares the `Origin` of every state-changing request
with it, and otherwise refuses them all, login included. The session cookie gets `Secure` from the HTTPS origin the browser announces
(`X-Forwarded-Proto` is not read). The login throttle counts per client address, which behind a proxy is the proxy's; it keeps 100,000 keys in memory at most, the oldest evicted (a first sign-in is never refused).

See also: [backup, restore and upgrade](backup-restore.md), [full disk](full-disk.md), [first run](first-run.md).

## Version and updates

Your version is in the account menu, at the bottom: « About » gives it with its date, and leads to the list of the versions published on GitHub (the most recent first, with what it changes). Koncierge checks nothing itself: it never calls GitHub.
