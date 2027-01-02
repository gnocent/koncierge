# Sauvegarde et restauration

Cette page répond à : comment copier la base pendant que Koncierge tourne, la récupérer, et passer à une version plus récente ?

```bash
koncierge backup [-config koncierge.yaml] <folder>
```

## Ce qu'elle copie

`meta.db` (versions des réglages, comptes, piste d'audit, accès plateforme), puis pour chaque cluster `marks.db` et un fichier par semaine
d'historique. Chaque fichier est copié par `VACUUM INTO` depuis une connexion en lecture (un instantané cohérent, l'écriture continue), vérifié par
`PRAGMA integrity_check`, puis synchronisé. La cible reproduit l'arborescence de `data_dir`. Sur le disque, `data_dir` et les dossiers des clusters et des sauvegardes sont en 0700, et `meta.db` (avec `-wal` et `-shm`) et les copies de sauvegarde en 0600 ; Koncierge les resserre au démarrage s'ils étaient plus ouverts.

## La cible

La commande refuse un dossier non vide, un dossier dans `data_dir`, un `data_dir` sans `meta.db` et (sous Linux) un disque dont
l'espace libre est inférieur à la taille de la base.
- Une cible qui n'existe pas est écrite à côté sous le nom `<folder>.partial`, puis renommée.
- Une cible vide (un volume monté) est remplie depuis `<target>/.partial`, puis remontée.
- Un échec ne laisse rien derrière lui. Une cible qui ne contient que `.partial` reste refusée : supprimez-la à la main.

## La sortie

Une ligne `ok <path> <size> <duration>` par fichier, puis `total` et `integrity verified (N files)`. Un fichier que la rétention a supprimé pendant la copie est listé comme `--` et n'est pas gardé. Codes de sortie : 0 ; 1 (configuration invalide, mauvaise cible, disque trop petit, copie ou contrôle échoué) ; 2 (usage).

## Restauration

Arrêtez Koncierge, remplacez le contenu de `data_dir` par le dossier de sauvegarde, démarrez Koncierge. L'historique reprend à la date de la
sauvegarde ; la collecte signale le trou (`collection_gap`).

## Mise à jour

Sauvegardez avec la version en service, arrêtez-la, remplacez le binaire, démarrez. La première commande de la version plus récente qui ouvre la
base, `serve` mais aussi `check` ou `user`, l'amène à son schéma, même si l'ancienne tourne encore. Si le schéma a changé, l'ancienne refuse
alors de démarrer (`database written by a newer version`) : revenir en arrière, c'est restaurer la sauvegarde.

## Limites

- Elle lit chaque fichier en entier : sur une grosse base, elle pèse sur le disque tant qu'elle dure (non mesuré sur de grosses bases).
- Chaque fichier est cohérent, mais ils sont pris à des moments différents (à quelques dizaines de secondes d'écart).
- Pas de sauvegarde incrémentale, compressée ou planifiée : planifiez la commande vous-même.

Voir aussi : [disque plein](full-disk.md), [déploiement](deploy.md), [YAML et base](../3-configure/yaml-and-database.md).
