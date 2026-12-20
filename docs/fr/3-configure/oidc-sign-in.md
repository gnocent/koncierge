# Connexion OIDC

Cette page répond à : comment se connecter par un fournisseur d'identité comme Keycloak, et quelles sont les limites ?

Avec `auth.mode: oidc`, Koncierge envoie la personne chez le fournisseur d'identité et prend le compte et les rôles dans le jeton d'identité. Il suit le flux authorization code avec PKCE (S256), un `state` et un `nonce`, chacun à usage unique, gardés dix minutes dans la mémoire du serveur et perdus à un redémarrage. Le fournisseur est interrogé à la première connexion, pas au démarrage.

## Réglages

| Clé | Sens |
|---|---|
| `auth.oidc.issuer` | Obligatoire. URL du fournisseur, `https://` (`http://` seulement pour localhost). |
| `auth.oidc.redirect_url` | Obligatoire. Le retour de Koncierge, déclaré chez le fournisseur : `https://<hôte>/api/v1/login/oidc/callback`. |
| `auth.oidc.client_id` | Obligatoire. |
| `auth.oidc.client_secret_file` | Fichier du secret du client, lisible par Koncierge seul. |
| `auth.oidc.ca_file` | Autorité interne du fournisseur, en plus de celles du système. |
| `auth.oidc.scopes` | Par défaut `openid`, `profile`, `email`. |
| `auth.oidc.username_claim` | Claim qui nomme le compte, `preferred_username` par défaut. |
| `auth.oidc.groups_claim` | Claim qui liste les groupes (une liste ou une chaîne seule), `groups` par défaut. |
| `auth.oidc.operator_groups`, `reader_groups` | Noms de groupes qui donnent le rôle global. L'un des deux est obligatoire, sauf si chaque cluster a ses propres groupes `access`. |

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

Dans Keycloak, crée un client confidentiel avec le flux standard, mets l'URI de redirection valide à la `redirect_url` ci-dessus, et ajoute un mapper « Group Membership » qui écrit les groupes dans le claim `groups` du jeton d'identité, sans le chemin complet.

## Rôles par groupes

Les noms sont comparés exactement, casse comprise : `Ops` n'est pas `ops`. Un groupe d'opérateurs l'emporte sur un groupe de lecteurs. Un cluster qui a ses propres groupes `access` donne ses rôles par ceux-là ([sécurité et approbations](security-and-approvals.md)). Qui n'a de rôle nulle part est refusé.

## Le compte de secours

Le compte local `admin` reste ouvert dans ce mode quand le serveur tourne avec `KONCIERGE_BOOTSTRAP_PASSWORD`. C'est le moyen de rentrer quand le fournisseur est mal réglé ou en panne. Un compte OIDC n'a pas de mot de passe : les actions qui demandent le mot de passe courant passent par `admin` ou par un super administrateur local.

## Limites

- Vérifié avec un fournisseur simulé seulement : aucun vrai fournisseur n'a encore été essayé. Essayez d'abord avec un compte de test.
- Les rôles sont ceux du moment de la connexion et restent figés jusqu'à `auth.session.max`. Un groupe retiré s'applique à la connexion suivante ; une connexion refusée faute de rôle ferme les sessions et retire les jetons du compte.
- Un jeton personnel créé en fin de session peut vivre jusqu'à `session.max` de plus : jusqu'à deux fois `session.max` après la dernière connexion.
- Un compte est lié à son sujet (`iss`, `sub`) à la première connexion, et un sujet à un seul nom. Choisis un claim de nom que l'utilisateur ne peut pas modifier lui-même. Avec `username_claim: email`, le jeton doit porter `email_verified: true`, sinon la connexion est refusée.
- Un nom a des lettres ASCII, des chiffres et `. _ - @ +`, 128 caractères au plus, et il est mis en minuscules. Un autre nom est refusé.
- Il n'y a pas encore de moyen de délier ou de supprimer un compte OIDC depuis l'interface.
- Une connexion à la fois par navigateur : avec deux onglets ouverts en même temps, le premier échoue ; il suffit de recommencer.
- Les adresses annoncées par le fournisseur (autorisation, jeton, clés) doivent être en `https`.
- Si le fournisseur n’envoie pas le claim de groupes (scope manquant, ou trop de groupes : certains fournisseurs envoient alors un lien au lieu de la liste), la connexion est refusée comme pour une personne sans groupe, et les sessions et les jetons personnels du compte sont retirés. Vérifie le claim avec un compte de test avant d’ouvrir le mode à tous.
- Le début de connexion (`GET /api/v1/login/oidc`) et son retour (`GET /api/v1/login/oidc/callback`) ne sont pas authentifiés : derrière un proxy inverse, limites-y le débit de ces deux adresses, comme pour la page de connexion. Un retour qui ne désigne personne va au journal applicatif, pas au journal d’audit.

## Connexions refusées

Un retour refusé va à `/login?error=<code>`. La page affiche une phrase, jamais le code ; le détail est dans le journal du serveur et le journal d'audit, jamais dans l'adresse.

| Code | Cas |
|---|---|
| `flow` | La connexion est inconnue, expirée (dix minutes) ou déjà utilisée. |
| `state` | Le `state` qui revient n'est pas celui qui a été envoyé. |
| `provider` | Le fournisseur est injoignable, ou a refusé l'échange. |
| `cancelled` | Le fournisseur revient avec un `error`, par exemple `access_denied` : la personne a annulé. |
| `token` | Le jeton d'identité ne se vérifie pas. |
| `denied` | Aucun groupe de la personne ne donne de rôle. |
| `account` | Le compte lui-même est refusé : nom non autorisé ou réservé (`admin`, le compte de secours, l'est), compte d'une autre source, ou sujet lié à un autre compte. |
| `failed` | Tout autre échec. |

Après un refus, « Se connecter avec un autre compte » repart par `GET /api/v1/login/oidc?other=1`, qui demande au fournisseur de proposer le choix du compte (`prompt=select_account`). Le menu du compte montre le fournisseur, le groupe qui donne le rôle et l'échéance de la session.

## Voir aussi

- [Sécurité et approbations](security-and-approvals.md)
- [YAML et base](yaml-and-database.md)
- [Référence : configuration](../reference/configuration.md)
