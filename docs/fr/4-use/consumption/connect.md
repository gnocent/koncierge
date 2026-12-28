# Connect

Les connecteurs des clusters Kafka Connect déclarés : lesquels ne tournent pas, et pourquoi.

## Ce que l'écran montre

Un verdict et les chiffres (tâches en marche, messages non lus, workers), puis les connecteurs en **Dessin** (d'où viennent les
données, le connecteur et ses tâches, où elles vont, sept jours d'échecs) ou en **Tableau**. « En échec, par » **Connecteur** ou
**Worker** change l'axe.

Un connecteur s'ouvre en quatre onglets :

- **Activité** (le premier) : ses échecs **Sur la période**, tâche par tâche, avec les gestes et les non lus de son consumer
  group ; ou leurs **Récurrences** sur 13 semaines.
- **Résumé** : les tâches, les causes probables d'un échec, le retard.
- **Flux** : qui l'alimente et qui attend ses données (voir plus bas).
- **Configuration** : les réglages, secrets masqués.

Sont des problèmes : un connecteur ou une tâche en échec, un Connect qui ne répond pas, un sink qui remplit sa dead letter
queue, des tâches sans assignation, un worker qui ne sert rien.

### Le flux d'un connecteur

Le **Dessin** va de gauche à droite. Pour un sink : qui écrit, les topics avec ce que chaque lecteur a lu, les autres consumer
groups, puis le système externe. Pour une source : d'où il lit, le connecteur, les topics écrits, qui les lit. L'épaisseur des
rubans est le débit ; bleu pour ce qui est produit, violet pour ce qui est lu, rouge pour un retard, rayures rouges pour ce qui
est produit et pas lu, hachures grises pour ce qui n'est pas connu.

Choisir un topic ou un lecteur : la colonne de droite dit ses chiffres (non lus, plus ancien, date à partir de laquelle des
messages se perdent) et mène à sa page ; Échap revient au choix de départ. Le **Tableau** donne une ligne
par topic et par lecteur.

Sont estimés : ce qui circule hors de Kafka (d'après ce qui y est écrit ou lu), la taille des non lus (d'après la taille
moyenne d'un message) et la date de perte (d'après la rétention ; une limite de taille peut l'avancer).

## Ce que tu peux faire

Quand le cluster est ouvert aux actions, chacune avec un aperçu : **Créer un connecteur**, **Redémarrer N échecs…** et
**Gestes par lot…** depuis la liste ; sur un connecteur **Redémarrer**, **Mettre en pause** (puis **Reprendre**), **Arrêter**,
**Modifier**, **Positions** et **Supprimer**. Une tâche a son propre redémarrage, et la configuration se copie.

## Raccourcis

Un connecteur ouvre sa fiche, son consumer group et ses topics ; leurs pages nomment à leur tour leurs connecteurs.

## Voir aussi

- [Consumer groups](groups.md)
- [Kafka Connect](../../3-configure/kafka-connect.md)
- [Topics](../data/topics.md)
