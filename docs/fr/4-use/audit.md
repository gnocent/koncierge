# Journal d'audit

Cette page répond à : qui a fait quoi sur n'importe quel cluster du serveur, et qu'est-ce que Koncierge a lu ?

## Ce qu'il montre

La piste d'audit de tout le serveur, tous clusters confondus. C'est le [Journal](operations/journal.md) sans le filtre de
cluster, avec une dimension de plus, **Cluster**. Indicateurs : Tout, Gestes, Lectures, Changements constatés, Refus,
Rétention. Vues : **Frise** et **Tableau** ; « une ligne par » auteur, objet ou cluster ; comptes par heure ou par jour.

Les gestes, les lectures et les refus sont gardés 365 jours ; les changements constatés sont gardés aussi longtemps que les
événements de chaque cluster. L'écran indique les deux. **Entrées plus anciennes** remonte plus loin.

Ces mêmes 365 jours (`AuditKept`) décident de ce qui quitte la base parmi le travail terminé : moves, rejeux, opérations et journaux Kafka Connect finis, approbations décidées ou expirées, silences finis et anciennes versions des réglages. Ce qui tourne reste toujours, comme les 5 derniers moves terminés de chaque cluster et genre et, pour les réglages, les 50 dernières versions, les 10 dernières confirmées et le parent de la version courante.

## Ce que vous pouvez faire

- Filtrer par période, type d'action, nature, auteur, objet ou texte ; cliquer une colonne des comptes pour garder cette période.
- **Mes actions** ne garde que vos lignes. **Exporter** enregistre la liste.

Il est ouvert aux opérateurs et aux super administrateurs. Les secrets et le contenu des messages ne sont jamais écrits.

## Voir aussi

- [Journal](operations/journal.md)
- [Approbations](operations/approvals.md)
- [Sécurité et approbations](../3-configure/security-and-approvals.md)
