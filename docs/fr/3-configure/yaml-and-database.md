# YAML et base de données

Cette page répond à : où règle-t-on quoi, et comment changer un réglage sans risque ?

## Le fichier est l'amorçage

Seules deux sections sont toujours lues dans le fichier YAML :

- `server` : adresse d'écoute, TLS du serveur, `data_dir`, `secrets_dir`.
- `auth` : mode (`none`, `local`, `ldap`, `oidc`), sessions, `super_admins`.

Les changer demande un redémarrage.

## La base possède le reste

Ces sections sont importées une fois, au premier démarrage sur un fichier qui les contient, comme version 1 :
`clusters`, `teams`, `masking`, `alerts`, `assistant`, `export` et l'annuaire (`auth.ldap`).
Ensuite, un changement qu'on leur fait dans le fichier est ignoré, avec un avertissement dans le log à chaque démarrage.
Une section qui écrit un secret en ligne reste dans le fichier (en lecture seule à l'écran) jusqu'à ce qu'elle soit nettoyée.
Les secrets viennent toujours de fichiers (`*_file`), jamais du texte du YAML.

## L'écran Réglages

`/settings` n'est ouvert qu'aux super administrateurs. Sections : Clusters, Équipes, Masquage, Alertes, Annuaire, Assistant, Export, puis un bloc en lecture seule « Amorçage (fichier YAML) ». Chacune a un onglet Formulaire et un onglet « YAML (expert) », et une étape « Voir le diff » qui montre la différence avant que rien ne soit écrit.

- Ce qu'un formulaire ne porte pas (règles et événements des alertes, PKCS12, collecte, rétention, familles...) est conservé et renvoyé vers l'onglet YAML.
- Un formulaire réécrit le YAML de sa section et en perd les commentaires.

## Versions

Chaque enregistrement est une version entière nouvelle : qui, quand, d'où (`ui`, `import`, `rollback`, `migration`), quelles sections, un commentaire facultatif de 500 caractères. L'historique n'est jamais réécrit : un retour arrière enregistre la copie d'une ancienne version comme une nouvelle, validée de nouveau par le programme en marche.

- Un enregistrement nomme la version dont il part ; si une autre a été enregistrée entre-temps, c'est un 409 `version_conflict` et rien n'est écrasé.
- L'export et l'import (`GET /api/v1/settings/export`, 1 Mio au plus) sont tout ou rien, avec un `dry_run` d'abord.

## Ce qui s'applique quand

| S'applique à chaud, à l'enregistrement | S'applique au prochain redémarrage |
|---|---|
| `teams`, `masking`, et dans `alerts` : `min_duration`, `saturation_days`, `disk_target`, `abandoned_days`, `producer_silent`, `partitioning`, `future_timestamp`, `notify`, `rules`, `events`, `shipped`, `procedures` | `alerts.webhook`, `mail`, `exclude`, `certificates` ; `clusters`, `assistant`, `export`, `auth.ldap` |

Un bandeau « Redémarrage demandé » réclame le redémarrage ; il n'y a pas de bouton. Si la version en vigueur ne passe plus la validation au démarrage, Koncierge remonte les versions qu'un démarrage a confirmées, la plus récente d'abord, et dit laquelle il a refusée.

## Ce qui demande une confirmation

Un changement qui retire une garde répond 409 `confirm_weaker` avec la liste de ce qui change : tout changement de `masking`, une famille d'approbation retirée, `actions.enabled`, `actions.produce` ou `actions.security` ouverts, `ldap://` sans TLS, un certificat non vérifié.
Ce qui pourrait envoyer un secret ailleurs (une nouvelle adresse, un transport plus faible, un nouveau fichier de secret) demande aussi le mot de passe actuel du super administrateur. Un nouveau `*_file` doit se trouver sous `server.secrets_dir`.

## L'annuaire et le compte de secours

Un changement de `auth.ldap` n'est pris qu'avec un test réussi (bind, recherche, connexion d'une vraie personne, groupes). Si l'annuaire est faux, le compte local `admin` se connecte avec `KONCIERGE_BOOTSTRAP_PASSWORD`, seulement quand le serveur a été redémarré avec cette variable. Le fichier du mot de passe de liaison du candidat doit être celui de la configuration en cours ou un fichier qu'aucune autre clé ne référence (sinon `ldap_bind_file_foreign`), pour qu'aucun autre secret ne parte vers un hôte candidat. La réponse donne l'étape et une classe d'erreur (`timeout`, `refused`, `dns`, `tls`, `ldap_<code>`, `other`) ; l'erreur brute va au journal du serveur, et l'audit garde l'hôte et le nom du fichier.

## Mode réparation

`koncierge serve -settings-from-yaml` prend le fichier comme configuration entière sur une installation jamais migrée ; sur une base qui contient des versions, il ne prend que l'amorçage.

## Voir aussi

- [Référence : configuration](../reference/configuration.md)
- [Sauvegarde et restauration](../2-install/backup-restore.md)
- [Sécurité et approbations](security-and-approvals.md)
