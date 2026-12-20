# API REST

Cette page répond à : comment l'API est-elle organisée, et comment l'appeler ?

L'API REST parle JSON sous `/api/v1`. L'interface web en est le seul client : tout ce que fait l'interface, l'API le fait.

## La description

Le document OpenAPI 3 est servi par le serveur en marche à `/api/v1/openapi.yaml`. Ses sources sont dans `internal/api/openapi/` : un
`head.yaml` (les conventions ci-dessous), `components.yaml` (schémas partagés) et un fichier par domaine dans `domains/` (home, topics, groups,
actions, alerts, flow, messages, operations, cleanup, schemas, ecosystem, security, settings, platform…). Lisez le document servi pour la
liste des routes : cette page ne la répète pas.

## Authentification

- **Session** : `POST /api/v1/login` pose le cookie `koncierge_session` (HttpOnly, SameSite=Strict, Secure sous HTTPS) et renvoie un
  jeton CSRF.
- **Requêtes qui modifient l'état** (tout sauf GET et HEAD) : elles portent le jeton dans `X-CSRF-Token`, un corps JSON avec
  `Content-Type: application/json` (ou l'en-tête `X-Requested-With: koncierge` sans corps), et ne doivent pas annoncer une autre origine.
- **Mode `oidc`** : `GET /api/v1/login/oidc` envoie le navigateur chez le fournisseur d'identité, et `GET /api/v1/login/oidc/callback` termine la connexion, pose le cookie de session et redirige vers `/` ; un refus redirige vers `/login?error=flow|state|provider|token|denied|failed` ([connexion OIDC](../3-configure/oidc-sign-in.md)).
- **Mode `none`** : ni session ni jeton ; chacun est un opérateur anonyme.
- **`/mcp`** prend un jeton personnel (`kc_...`) ou un secret de plateforme (`kcp_...`) en `Authorization: Bearer`
  ([outils MCP](mcp-tools.md)).

## Conventions

- Les erreurs sont `{"error": message, "code": code}`, avec des codes comme `bad_request`, `unauthenticated`, `forbidden` (rôle d'opérateur
  requis), `not_found`, `throttled`, `storage_full`.
- Un cluster où la personne n'a aucun rôle répond 404, comme s'il n'existait pas.
- Les dates sont en millisecondes epoch ou en RFC 3339 ; `at` vaut maintenant par défaut et donne la vue à une date passée (les contrôles de configuration, `/clusters/{id}/checks`, refusent `at` : ils jugent le dernier relevé seulement).
- Les listes prennent `limit` et `offset` et répondent `{"total", "offset", "items"}`.
- Les gestes suivent aperçu, confirmation, trace : une route de plan renvoie l'aperçu, puis l'action s'exécute au nom de la personne.

## Autres points d'accès

`GET /healthz` (processus en vie), `GET /metrics` (format Prometheus, sans session ; avec `server.metrics_token_file` il demande `Authorization: Bearer` et ajoute l'état de Kafka par cluster, voir [export vers l'observabilité](../3-configure/observability-export.md) ; réservez-le au réseau de supervision).

Voir aussi : [outils MCP](mcp-tools.md), [déploiement](../2-install/deploy.md), [comment ça marche](../1-understand/how-it-works.md).
