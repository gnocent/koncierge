# Un consumer group

La page d'un groupe ; la lecture d'un topic par le groupe s'ouvre dessous.

## Les volets

- **Résumé** : le flux du groupe, son mot d'état et ses verdicts (une partition bloquée depuis une date, une partition
  chaude qui porte plus de la moitié du retard).
- **Retard** : le retard par topic, sur une seule échelle absolue : **Carte** (par partition, groupé par topic), **Temps**,
  **Rétention** (un groupe que la rétention rattrape est signalé avant qu'il perde des messages), **Courbes**, **Heatmap**,
  **Tableau**.
- **Membres** : **Répartition** (la part que porte chaque membre face à la part équitable), **Carte**, **Machines**,
  **Temps**, **Tableau**. Les groupes qui s'assignent eux-mêmes leurs partitions sont reconnus, et jugés sur leurs positions.
- **Réglages** : « Qui y a accès » (les ACL qui touchent le groupe, comme Kafka les calcule), les règles d'alerte qui le
  surveillent avec un lien pour en créer une, et un lien vers les positions enregistrées.
- **Activité** : les commits (**Barres** ou **Tableau**), les rééquilibrages (**Ruban**) et les événements ; les dates exactes
  viennent du topic interne des offsets quand Koncierge peut le lire, sinon des captures, et l'écran dit lesquelles.

## Deux grandeurs, jamais mélangées

L'**âge du plus ancien non lu** est borné par ce qui a été observé ; la borne haute reste ouverte (« plus de… ») plutôt que
fausse. Le **rattrapage estimé** est le temps de lire ce qui attend pendant que le topic continue d'être écrit.

## Ce que tu peux faire

Depuis la barre d'actions, chacune avec un aperçu par partition : **Repositionner** (au début ou à la fin du log, un offset,
une date, en relatif), **Aligner** (sur une autre position, comme la plus ancienne ou la plus récente des groupes qui lisent le
topic), **Préparer un consumer group neuf** (vide et déjà positionné comme celui-ci, au début, à la fin, à une date ou selon un
plan importé ; ce groupe n'est pas touché), **Nettoyer** (garder un groupe lecteur par topic), **Supprimer les offsets** et
**Supprimer le consumer group**. **Photo** et **Annoter** sont là aussi. Sur la page d'un groupe qui lit un topic (clique sur le
topic) tu trouves aussi **Transférer la lecture**, qui copie les positions vers un groupe arrêté, et **Purger jusqu’à sa
position**.

Un groupe supprimé, ou une écriture sur les positions, s'annule depuis le [Journal](../operations/journal.md) : **Restaurer**
sur sa ligne recrée le groupe aux positions que le journal a gardées.

Un utilisateur sans le droit voit « Droit manquant ».

## Voir aussi

- [Consumer groups](groups.md)
- [Messages](../data/messages.md)
- [Journal](../operations/journal.md)
- [Un groupe prend du retard](../../5-journeys/group-falls-behind.md)
