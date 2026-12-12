# Déployer

Cette page répond à : comment exécuter Koncierge comme un service ?

## systemd

`deploy/koncierge.service` s'exécute sous un utilisateur éphémère dans un bac à sable ; son en-tête donne les étapes. Il n'est pas installé pour
vous. Il demande systemd 247 ou plus (`LoadCredential`).

```bash
install -m 0755 koncierge /usr/local/bin/koncierge
install -d -m 0700 /etc/koncierge
install -m 0600 koncierge.yaml /etc/koncierge/koncierge.yaml
install -m 0644 koncierge.service /etc/systemd/system/koncierge.service
systemctl daemon-reload && systemctl enable --now koncierge
```

En authentification locale, mettez `KONCIERGE_BOOTSTRAP_PASSWORD=...` dans `/etc/koncierge/koncierge.env` (mode 0600).

## Docker

L'image ne contient que le binaire. Montez votre configuration et un volume pour les données.

```bash
docker build -t koncierge .
docker run -p 8090:8090 \
  -v ./koncierge.yaml:/etc/koncierge/koncierge.yaml:ro \
  -v koncierge-data:/var/lib/koncierge koncierge
```

La configuration doit écouter sur `0.0.0.0` (`server.listen: 0.0.0.0:8090`), ce qui n'est pas local : demandez `auth.mode: local` ou `ldap`,
sinon le conteneur s'arrête au démarrage (sauf `auth.allow_unauthenticated_network: true`, pour un réseau fermé).

## Santé et métriques

`GET /healthz` dit que le processus vit et reste à 200 même si un cluster est en panne. L'état d'un cluster est dans
`GET /api/v1/clusters/{id}/summary`. `GET /metrics` n'exige pas de session et nomme les clusters : réservez-le au réseau de supervision.

## Derrière un reverse proxy

Transmettez l'en-tête `Host` d'origine (nginx : `proxy_set_header Host $host;`) : Koncierge y compare l'`Origin` de chaque requête qui modifie l'état,
et sinon les refuse toutes, la connexion comprise. Le cookie de session reçoit `Secure` d'après l'origine HTTPS annoncée par le navigateur
(`X-Forwarded-Proto` n'est pas lu). Le frein sur les connexions compte par adresse de client, qui derrière un proxy est celle du proxy.

Voir aussi : [sauvegarde et restauration](backup-restore.md), [disque plein](full-disk.md), [premier démarrage](first-run.md).
