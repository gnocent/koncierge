# Disque plein

Cette page répond à : que fait Koncierge quand le disque de `data_dir` est plein, et comment reprend-il ?

Koncierge écrit son historique et `meta.db` dans `data_dir`. Quand il n'y a plus de place, le processus reste en vie et les écrans qui ne font que lire
continuent de répondre.

## Tant que le disque est plein

- Une écriture en base refusée faute de place répond 503 `storage_full` (« le disque est plein »). La connexion, la création d'un jeton et les
  préférences répondent `storage_full` ; les écrans de lecture continuent.
- Une session valide dont l'activité ne peut pas être écrite n'est pas refusée ; l'échec est journalisé une fois par minute. Si l'échec dure plus que le
  délai d'inactivité (`auth.session.idle`, 12 h par défaut), même un opérateur actif est déconnecté.
- `/healthz` reste à 200.

## Ce que voit l'opérateur

Le problème sévère `storage_failed` apparaît en deux cycles, avec `since` (le premier échec) et `cause: "disk_full"`. La carte de
l'écran d'accueil dit « disque plein », avec `data_dir` et les octets encore libres.

## Une fois le disque libéré

- La collecte reprend à la lecture suivante ; un événement `collection_gap` donne les bornes du trou.
- L'historique gardé en mémoire est écrit (nouvel essai à chaque cycle d'offsets), et `storage_failed` retombe un cycle plus tard.
- La rétention reprend ; une purge échouée est retentée après 5 minutes, puis l'attente double jusqu'à une heure.

## Démarrer sur un disque plein

Koncierge ne démarre pas avec seulement quelques Kio libres (il doit créer les fichiers `-wal` et `-shm` ; 64 Kio échoue, 1 Mio démarre). L'erreur
dit quoi faire : libérer de la place et redémarrer. Sous une politique de redémarrage, le processus boucle tant que le disque est plein.

## Limites

L'essai a utilisé un petit volume `tmpfs` et un cluster simulé, pas un vrai disque. Un échec d'écriture qui dure fait perdre les plus anciens blocs du
tampon de séries (64 Mio au plus par tampon) : les courbes gardent un trou.

Voir aussi : [sauvegarde et restauration](backup-restore.md), [empreinte](../1-understand/footprint.md), [déploiement](deploy.md).
