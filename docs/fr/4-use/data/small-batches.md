# Petits lots : régler Logstash

Kafka écrit, copie et confirme lot par lot. Des messages envoyés un par un lui coûtent donc dix fois plus d'écritures que les
mêmes par lots de dix. **[Topics](topics.md)** par **Lots** montre les topics concernés et donne le bloc à copier :
la fin de la [vidéo des écritures lentes](../physical/slow-writes.md) le montre.

## Quand un topic est à regrouper

Un lot plein tient au moins 10 messages, sans attendre plus d'une seconde. Un topic dont les lots sont remplis à moins de la
moitié peut gagner. Ces topics sont jugés ensemble : tant que des lots pleins épargneraient plus de 5 % des lots du cluster, le
plus gros gain est signalé, et avec lui les topics semblables. Beaucoup de petits topics comptent donc autant qu'un gros.
Koncierge lit les 50 topics les plus écrits.

## Les réglages

- **Messages de plus de 1,6 Kio** : `batch_size` vaut 16 Kio par défaut. À 10 Kio le message, un lot n'en contient qu'un seul.
  Le monter entre 128 et 512 Kio. Cela sert même quand chaque partition reçoit peu : sans clé, Logstash remplit une partition à
  la fois.
- **Clé (`message_key`) ou `partitioner` `round_robin`** : les messages se dispersent entre les partitions, et les lots restent
  petits. Garder une clé seulement si l'ordre par clé compte.
- **Une clé, ou plusieurs topics dans un même Logstash** : son paquet (`pipeline.batch.size`, 125 messages) se partage entre les
  partitions, ou entre les topics, et chacun n'en reçoit que quelques-uns. C'est le cas dès quatre topics à 10 Kio le message,
  dès deux à 3 Kio. Le monter à 500 au moins, et mettre `linger_ms` à 20 avec lui : ce qu'un worker envoie d'un coup part alors
  dans les mêmes lots.
- **`linger_ms` ne va jamais seul.** Un worker attend toutes les réponses à son paquet avant de prendre le suivant, et `linger_ms`
  allonge chacune de ces attentes. Avec le paquet par défaut, un worker à pleine charge perd la moitié de son débit. À 5 ms, il
  réunit moins de messages ; au-delà de 20, il n'ajoute presque rien.
- **À faible débit, un gros paquet fait attendre.** Un worker garde ses messages jusqu'à ce que son paquet soit plein, tant qu'il
  en arrive un au moins toutes les 50 ms (`pipeline.batch.delay`). L'écran dit combien, pour un et pour quatre workers
  (`pipeline.workers`) : l'attente se multiplie par leur nombre. Sous 20 messages par seconde et par worker, le paquet part presque
  vide, et ces deux réglages ne changent presque rien.
- **`buffer_memory`** est dans le bloc quand les lots de toutes les partitions dépassent ses 32 Mio par défaut.
- **`compression_type => "lz4"`** réduit ce qu'il y a à écrire et à copier. `zstd` réduit davantage et coûte plus de processeur :
  à essayer si le réseau est la limite, ce que Koncierge ne mesure pas.

## Ce que cela change

Mesuré avec Logstash 8.19, trois brokers aux journaux en mémoire, des messages de 10 Kio compressés en `lz4`, `acks=1` et sans clé.

**À pleine charge**, un seul worker et une source sans limite :

| Réglage | 1 topic | 10 topics | 25 topics |
| --- | --- | --- | --- |
| par défaut | | 4 700 messages par seconde, 1 par lot | |
| `batch_size` à 131072 | 6 100, 10 par lot | 6 100, 4,7 par lot | 6 600, 2,7 par lot |
| et `linger_ms` à 20, **seul** | 3 400, 10,8 par lot | 3 100, 6,8 par lot | |
| et `linger_ms` à 20 avec `pipeline.batch.size` à 500 | 6 400, 11,2 par lot | 6 300, 8,4 par lot | 6 300, 7,1 par lot |
| et `pipeline.batch.size` à 500, sans `linger_ms` | | 7 100, 6,7 par lot | 7 900, 5,1 par lot |

Même avec ce paquet, `linger_ms` coûte donc 11 à 20 % du débit d'un worker, contre des lots mieux remplis. Si c'est Logstash qui
peine, essayer d'abord le paquet sans lui.

Avec une clé tirée au hasard, 10 topics de 6 partitions : 5 700 messages par seconde et 1,6 par lot avec `batch_size`, puis 6 200
et 5,9 par lot avec les deux autres réglages.

**À faible débit**, 25 topics, 250 messages par seconde en tout et quatre workers :

| Réglage | Messages par lot | Attente d'un message dans Logstash |
| --- | --- | --- |
| `batch_size` à 131072 | 2,9 | 1 s en moyenne, 2 s au plus |
| et `linger_ms` à 20 avec `pipeline.batch.size` à 250 | 6,2 | 2 s, 4 s au plus |
| et `linger_ms` à 20 avec `pipeline.batch.size` à 500 | 7,5 | 4 s, 8 s au plus |

Avec une clé, un topic de 48 partitions à 300 messages par seconde passe de 2 messages par lot à 6,2 avec les deux autres
réglages, et l'attente de 0,8 à 3,3 s en moyenne. À 10 messages par seconde, le paquet ne se remplit plus : 4 messages par lot
avec 125 comme avec 500.

Un seul topic sans clé n'a besoin que de `batch_size`, même à 60 messages par seconde sur 48 partitions : 8 messages par lot au
lieu d'un.

## Voir aussi

- [Topics](topics.md)
- [Écritures lentes](../physical/slow-writes.md)
