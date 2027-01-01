# Sécurité et confiance

Cette page répond à : que peut écrire Koncierge sur mon cluster, qui peut s'y connecter, où envoie-t-il des données,
et comment a-t-il été vérifié ?

## Ce que Koncierge lit

L'API Admin de Kafka : topics, partitions, offsets, groupes, configurations, répertoires de logs, ACL. Le contenu des messages n'est montré que sur un geste d'un utilisateur, avec l'ACL `Read`, et masqué par vos [règles](../3-configure/masking.md). Les ACL minimales sont dans [prérequis](../2-install/requirements.md).

Deux lectures sont automatiques. Quand un consumer group semble bloqué, Koncierge lit les messages après sa position, environ 6 Mio par partition et vingt partitions par cycle au plus, jusqu'au premier que le groupe pourrait recevoir, pour savoir si une transaction annulée l'explique : il n'en garde et n'en montre rien. Sans `Read` sur le topic, ou avec `messages.enabled: false` sur le cluster, il ne lit rien et le groupe reste dit bloqué. Et il suit des topics internes, qui ne contiennent aucun de vos messages : `__consumer_offsets` (`collect.consumer_offsets: false` l'arrête), `_schemas` si vous déclarez un registre de schémas (`schema_registry.history_topic: ""` l'arrête), et `__cluster_metadata` si vous déclarez `controller`.

## Ce qu'il peut écrire

Rien, par défaut. Les changements sont fermés par cluster : `clusters[].actions.enabled` vaut `false` tant que vous ne
le changez pas. Deux autres gardes restent fermées en plus : `actions.security` (ACL, comptes SCRAM, quotas) et
`actions.produce` (écriture de messages). `actions.approval` demande l'accord d'un second opérateur. Seul le rôle
opérateur peut agir. Voici toutes les actions du code :

| Famille | Actions |
|---|---|
| Topics | `topic.create` `topic.config` `topic.partitions` `topic.delete` `topic.purge` `topic.copy` |
| Messages | `message.produce` (exige `actions.produce`) `topic.replay` |
| Offsets | `offsets.reset` `offsets.align` `offsets.delete` `offsets.clean` |
| | `offsets.restore` `offsets.transfer` `offsets.skip` |
| Groupes | `group.delete` `group.remove_member` |
| Placement | `placement.move` `placement.drain` `placement.replication` `placement.leaders` |
| | `placement.rebalance` `placement.undo` `placement.cancel` `placement.retry` `placement.unthrottle` |
| ACL, comptes, quotas | `acl.create` `acl.delete` `scram.upsert` `scram.delete` `quota.set` `quota.delete` |
| Schémas | `schema.compat` `schema.register` `schema.delete` (le registre seulement) |
| Connect | `connector.create` `connector.config` `connector.delete` `connector.pause` `connector.resume` |
| | `connector.stop` `connector.restart` `connector.offsets` `connector.bulk` `connector.log` `task.restart` |

Chaque action montre un aperçu qui n'écrit rien, demande une confirmation qui exécute ce que l'aperçu montrait, et
laisse une trace dans le [journal](../4-use/operations/journal.md) et l'[audit](../4-use/audit.md). Une action d'une
famille listée dans `actions.approval` attend [un autre opérateur](../4-use/operations/approvals.md). Détails :
[sécurité et approbations](../3-configure/security-and-approvals.md).

Koncierge note aussi ce qu'il refuse : une requête sans session, venue d'un autre site, sans son jeton anti-CSRF, une connexion freinée après trop d'essais, et une action au-dessus du rôle de la personne. Chacune est une ligne `auth.denied` avec son motif, visible dans le filtre Refus de l'[audit](../4-use/audit.md). Le refus d'une personne connue est écrit une fois par route, cluster et motif toutes les 10 minutes ; un refus anonyme une fois par adresse et par motif toutes les 10 minutes, 60 lignes par heure au plus, et la ligne anonyme suivante dit combien ont été laissés de côté.

## Qui peut se connecter

`auth.mode` vaut `none`, `local` (comptes dans Koncierge), `ldap` (un annuaire, les groupes donnent les rôles) ou `oidc`
(un fournisseur d'identité, les groupes donnent aussi les rôles : [connexion OIDC](../3-configure/oidc-sign-in.md)). Rôles :
lecteur et opérateur, par cluster ; le super administrateur seul accède aux réglages ([premier lancement](../2-install/first-run.md)).

Sans authentification, Koncierge refuse de démarrer sauf s'il écoute sur `127.0.0.1` (ou `::1`, `localhost`).
Ailleurs, il faut `auth.allow_unauthenticated_network: true`, et il avertit. Avec authentification mais sans
`server.tls` hors d'une adresse locale, il avertit que les mots de passe circulent en clair.

## Où il se connecte

Seulement à ce que vous configurez : vos clusters Kafka, workers Connect, registres de schémas, agents de métriques,
l'annuaire (LDAP), le fournisseur d'identité (OIDC), les exports (OTLP, Elasticsearch), le courrier, les webhooks et le modèle de l'assistant. Rien
d'autre. Aucune télémétrie, aucune vérification de mise à jour, aucune police ni aucun script chargé chez un tiers.

## L'assistant

Désactivé par défaut. Il parle à tout service compatible avec l'API OpenAI : une passerelle d'entreprise, un modèle
hébergé chez vous ou en local, ou un service public. Le projet l'a testé au travers d'OpenRouter avec plusieurs
modèles, et avec un modèle local sur processeur seul ([essai](../4-use/assistant-local-model.md)). Il envoie la
topologie, les noms et les chiffres ; jamais le contenu des messages, jamais les mots de passe. Il n'exécute aucune
action sur un cluster : il prépare un plan que vous confirmez vous-même. Il n'écrit que votre
[tableau personnel](../4-use/dashboard.md), dont chaque écriture s'annule, et le commentaire qu'il ajoute à une alerte
confirmée. Voir [assistant](../4-use/assistant.md). La [dictée](../4-use/voice-dictation.md) n'envoie le son qu'à votre serveur de transcription ; la [voix du serveur](../4-use/read-aloud.md), facultative, reçoit les phrases à lire une à une ; Koncierge garde les derniers sons en mémoire, jamais le texte.

## Comment c'est vérifié

Koncierge est écrit avec une IA, sous la direction et la vérification d'un humain : spécification, cadrage, recette.
Avant chaque version, environ 4 300 tests de bout en bout de l'interface et une suite Go avec détection de courses
sont joués. La version 0.34 a été vérifiée sur un banc Docker de 12 brokers et sur un mini-banc sécurisé (SASL, SCRAM,
TLS, ACL). Un simulateur tient lieu de grands clusters. Le code qui écrit sur un cluster a eu une relecture séparée,
par une IA qui ne l'avait pas écrit ; toutes les lignes n'ont pas été relues par un humain. Limites : c'est une bêta,
et elle n'a jamais tourné sur un cluster de production ([limites](limits.md), et l'avertissement du
[README](../../../README_fr.md)).

## Voir aussi

- [Sécurité et approbations](../3-configure/security-and-approvals.md)
- [Masquage](../3-configure/masking.md)
- [Limites](limits.md)
