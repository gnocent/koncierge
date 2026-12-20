# OIDC sign-in

This page answers: how do people sign in through an identity provider such as Keycloak, and what are the limits?

With `auth.mode: oidc` Koncierge sends the person to the identity provider and takes the account and the roles from the ID token. It uses the authorization code flow with PKCE (S256), a `state` and a `nonce`, each used once, kept ten minutes in the server memory and lost at a restart. The provider is asked at the first sign-in, not at the start.

## Settings

| Key | Meaning |
|---|---|
| `auth.oidc.issuer` | Required. URL of the provider, `https://` (`http://` only for localhost). |
| `auth.oidc.redirect_url` | Required. The callback of Koncierge, registered at the provider: `https://<host>/api/v1/login/oidc/callback`. |
| `auth.oidc.client_id` | Required. |
| `auth.oidc.client_secret_file` | File holding the client secret, readable by Koncierge only. |
| `auth.oidc.ca_file` | Internal authority of the provider, besides the system ones. |
| `auth.oidc.scopes` | Default `openid`, `profile`, `email`. |
| `auth.oidc.username_claim` | Claim that names the account, default `preferred_username`. |
| `auth.oidc.groups_claim` | Claim that lists the groups (a list or a single string), default `groups`. |
| `auth.oidc.operator_groups`, `reader_groups` | Group names that give the global role. One of the two is required, unless every cluster has its own `access` groups. |

```yaml
auth:
  mode: oidc
  oidc:
    issuer: https://sso.example.org/realms/kafka
    client_id: koncierge
    client_secret_file: /run/secrets/oidc_client_secret
    redirect_url: https://koncierge.example.org/api/v1/login/oidc/callback
    groups_claim: groups
    operator_groups: [kafka-operators]
    reader_groups: [kafka-readers]
```

In Keycloak, create a confidential client with the standard flow, set the valid redirect URI to the `redirect_url` above, and add a "Group Membership" mapper that writes the groups in the `groups` claim of the ID token, with the full path turned off.

## Roles by groups

The names are compared exactly, case included: `Ops` is not `ops`. An operator group wins over a reader group. A cluster with `access` groups of its own gives its roles from those groups ([security and approvals](security-and-approvals.md)). Someone who has a role nowhere is refused.

## The rescue account

The local account `admin` stays open in this mode when the server runs with `KONCIERGE_BOOTSTRAP_PASSWORD`. It is the way back in when the provider is wrong or down. An OIDC account has no password: the actions that ask for the current password go through `admin` or a local super administrator.

## Limits

- Checked against a simulated provider only: no real one was tried yet. Try it with a test account first.
- Roles are those of the moment of the sign-in and stay as they are until `auth.session.max`. A group removed applies at the next sign-in; a sign-in refused for lack of role closes the sessions and removes the tokens of the account.
- A personal token made at the end of a session may live up to `session.max` more: up to twice `session.max` after the last sign-in.
- An account is bound to its subject (`iss`, `sub`) at the first sign-in, and a subject to one name. Choose a name claim that the user cannot edit. With `username_claim: email`, the token must carry `email_verified: true`, or the sign-in is refused.
- A name has ASCII letters, digits and `. _ - @ +`, 128 characters at most, and is lower-cased. Another name is refused.
- There is no way yet to unbind or delete an OIDC account from the interface.
- One sign-in at a time per browser: with two tabs open at once, the first fails; start again.
- The addresses the provider announces (authorization, token, keys) must be `https`.
- If the provider does not send the groups claim (scope missing, or too many groups: some providers then send a link instead of the list), the sign-in is refused like for someone with no group, and the sessions and personal tokens of the account are removed. Check the claim with a test account before opening the mode to everyone.
- The start of the sign-in (`GET /api/v1/login/oidc`) and its return (`GET /api/v1/login/oidc/callback`) are not authenticated: behind a reverse proxy, rate-limit both addresses there, like the sign-in page. A return that names nobody goes to the application log, not to the audit trail.

## Refused sign-ins

A refused return goes to `/login?error=<code>`. The page shows a sentence, never the code; the details are in the log and the audit trail, never in the address.

| Code | Case |
|---|---|
| `flow` | The sign-in is unknown, expired (ten minutes) or already used. |
| `state` | The `state` that comes back is not the one that was sent. |
| `provider` | The provider is unreachable, or refused the exchange. |
| `cancelled` | The provider came back with an `error`, for example `access_denied`: the person cancelled. |
| `token` | The ID token does not verify. |
| `denied` | No group of the person gives a role. |
| `account` | The account itself is refused: name not allowed or reserved (`admin`, the rescue account, is), an account of another source, or a subject bound to another account. |
| `failed` | Any other failure. |

After a refusal, "Sign in with another account" starts again with `GET /api/v1/login/oidc?other=1`, which asks the provider to offer the choice of the account (`prompt=select_account`). The menu of the account shows the provider, the group that gave the role and the end of the session.

## See also

- [Security and approvals](security-and-approvals.md)
- [YAML and database](yaml-and-database.md)
- [Reference: configuration](../reference/configuration.md)
