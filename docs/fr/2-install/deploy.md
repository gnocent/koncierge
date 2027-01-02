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

La configuration doit écouter sur `0.0.0.0` (`server.listen: 0.0.0.0:8090`), ce qui n'est pas local : demandez `auth.mode: local`, `ldap` ou `oidc`,
sinon le conteneur s'arrête au démarrage (sauf `auth.allow_unauthenticated_network: true`, pour un réseau fermé).

L'image déclare un contrôle de santé : toutes les 10 secondes, Docker lance `koncierge healthcheck`, qui lit `server.listen`
et `server.tls` dans `/etc/koncierge/koncierge.yaml` et appelle `/healthz` sur la boucle locale. `docker ps` affiche `healthy`
en 20 secondes environ, et Compose peut l'attendre (`up --wait`, `depends_on` avec `condition: service_healthy`). Si la
configuration est montée ailleurs, redéfinissez le contrôle dans sa forme exec (l'image n'a pas de shell, donc
`--health-cmd` de `docker run`, qui en passe par un, ne marche pas), par exemple dans Compose :

```yaml
healthcheck:
  test: ["CMD", "/koncierge", "healthcheck", "-config", "/config/koncierge.yaml"]
```

`-url https://hote:8090` à la place de `-config` sonde une adresse donnée.

## Santé et métriques

`GET /healthz` dit que le processus vit et reste à 200 même si un cluster est en panne ; `koncierge healthcheck -config koncierge.yaml`
le demande en ligne de commande et sort avec 0 ou 1. L'état d'un cluster est dans
`GET /api/v1/clusters/{id}/summary`. `GET /metrics` n'exige pas de session et nomme les clusters.
Réservez-le au réseau de supervision, ou protégez-le par un jeton : `server.metrics_token_file` donne le chemin d'un fichier, et la page
répond alors `401` sans `Authorization: Bearer <jeton>`. Avec un jeton, elle donne aussi l'état de Kafka : voir
[export vers l'observabilité](../3-configure/observability-export.md).

## Derrière un reverse proxy

Transmettez l'en-tête `Host` d'origine (nginx : `proxy_set_header Host $host;`) : Koncierge y compare l'`Origin` de chaque requête qui modifie l'état,
et sinon les refuse toutes, la connexion comprise. Le cookie de session reçoit `Secure` d'après l'origine HTTPS annoncée par le navigateur
(`X-Forwarded-Proto` n'est pas lu). Le frein sur les connexions compte par adresse de client, qui derrière un proxy est celle du proxy ; il garde 100 000 clés au plus en mémoire, les plus anciennes évincées (une première connexion n'est jamais refusée).

Voir aussi : [sauvegarde, restauration et mise à jour](backup-restore.md), [disque plein](full-disk.md), [premier démarrage](first-run.md).

## Version et mises à jour

Votre version est dans le menu du compte, en bas : « À propos » la donne avec sa date, et mène à la liste des versions publiées sur GitHub (la plus récente en haut, avec ce qu'elle change). Koncierge ne vérifie rien lui-même : il n'appelle jamais GitHub.
