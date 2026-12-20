# REST API

This page answers: how is the API organised, and how do I call it?

The REST API speaks JSON under `/api/v1`. The web interface is its only client, so everything the interface does, the API does.

## The description

The OpenAPI 3 document is served by the running server at `/api/v1/openapi.yaml`. Its sources are in `internal/api/openapi/`: a
`head.yaml` (the conventions below), `components.yaml` (shared schemas) and one file per domain in `domains/` (home, topics, groups,
actions, alerts, flow, messages, operations, cleanup, schemas, ecosystem, security, settings, platform...). Read the served document for the
list of routes: this page does not repeat them.

## Authentication

- **Session**: `POST /api/v1/login` sets the cookie `koncierge_session` (HttpOnly, SameSite=Strict, Secure over HTTPS) and returns a
  CSRF token.
- **State-changing requests** (anything but GET and HEAD) carry the token in `X-CSRF-Token`, a JSON body with
  `Content-Type: application/json` (or the header `X-Requested-With: koncierge` without a body), and must not announce another origin.
- **Mode `oidc`**: `GET /api/v1/login/oidc` sends the browser to the identity provider, and `GET /api/v1/login/oidc/callback` ends the sign-in, sets the session cookie and redirects to `/`; a refusal redirects to `/login?error=flow|state|provider|token|denied|failed` ([OIDC sign-in](../3-configure/oidc-sign-in.md)).
- **Mode `none`**: no session and no token; everybody is an anonymous operator.
- **`/mcp`** takes a personal token (`kc_...`) or a platform secret (`kcp_...`) as `Authorization: Bearer`
  ([MCP tools](mcp-tools.md)).

## Conventions

- Errors are `{"error": message, "code": code}`, with codes such as `bad_request`, `unauthenticated`, `forbidden` (operator role
  required), `not_found`, `throttled`, `storage_full`.
- A cluster where the person has no role answers 404, as one that does not exist.
- Dates are epoch milliseconds or RFC 3339; `at` defaults to now, and gives the view at a past date (the configuration checks, `/clusters/{id}/checks`, refuse `at`: they judge the latest reading only).
- Lists take `limit` and `offset` and answer `{"total", "offset", "items"}`.
- Gestures follow preview, confirmation, trace: a plan route returns the preview, then the action runs under the person's name.

## Other endpoints

`GET /healthz` (process alive), `GET /metrics` (Prometheus format, no session; with `server.metrics_token_file` it asks for `Authorization: Bearer` and adds the state of Kafka per cluster, see [export to observability](../3-configure/observability-export.md); keep it on the monitoring network).

See also: [MCP tools](mcp-tools.md), [deploy](../2-install/deploy.md), [how it works](../1-understand/how-it-works.md).
