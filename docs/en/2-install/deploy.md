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

The configuration must listen on `0.0.0.0` (`server.listen: 0.0.0.0:8090`), which is not local: ask for `auth.mode: local` or `ldap`,
else the container stops at start (unless `auth.allow_unauthenticated_network: true`, for a closed network).

## Health and metrics

`GET /healthz` says the process lives and stays 200 while a cluster is down. The state of a cluster is in
`GET /api/v1/clusters/{id}/summary`. `GET /metrics` needs no session and names the clusters: keep it to the monitoring network.

## Behind a reverse proxy

Pass the original `Host` header (nginx: `proxy_set_header Host $host;`): Koncierge compares the `Origin` of every state-changing request
with it, and otherwise refuses them all, login included. The session cookie gets `Secure` from the HTTPS origin the browser announces
(`X-Forwarded-Proto` is not read). The login throttle counts per client address, which behind a proxy is the proxy's.

See also: [backup and restore](backup-restore.md), [full disk](full-disk.md), [first run](first-run.md).
