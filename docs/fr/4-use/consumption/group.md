# Un consumer group

La page d'un groupe ; la lecture d'un topic par le groupe s'ouvre dessous. Six volets ; elle s'ouvre sur **Activité**.

## Les volets

- **Activité** : d'abord les alertes (coordinateur perdu, partitions bloquées, verdict quand il n'est pas sain, gestion
  manuelle, bannière des rééquilibrages), une ligne d'identité (état, protocole, stratégie, membres et machines, topics lus,
  partitions, coordinateur), un bandeau de cinq tuiles (Charge, Entrant / sortant, Retard, Taille, Équilibre, chacune avec sa
  mini-courbe ; c'est le bandeau commun : une tuile n'est jamais colorée plus grave que le groupe quand il est Sain ou À surveiller, et un clic n'importe où sur elle mène où mène sa flèche) et le fil : un axe de temps commun et cinq couloirs. **Flux** : le produit dans les topics lus au-dessus de
  l'axe, le lu par le groupe en miroir au-dessous, le retard entre les deux, et le ruban lu qui se divise vers les machines.
  **Topics lus** : une ligne par topic, teintée par son retard ; un clic isole le topic. **Membres** : une ligne par membre,
  groupés par machine, teinte = débit lu, avec l'écart du moment (« de X à Y msg/s (×n) »). **Partitions** : le retard converti
  en durée, avec à droite le retard du moment, le pic de la fenêtre et la légende (0 / 1 min / 5 min / 15 min +).
  **Réservoir** : ce qui reste à lire et la marge avant perte.
- **Description** : ce qu'est le groupe : identité, le flux du groupe (topics lus, le groupe, puis machines ou partitions et
  membres, avec un volet de droite), le coordinateur et le leader, les clients et mentions (Connect, Streams),
  l'**Assignation** (une case par partition d'un topic, colorée par membre), les réglages essentiels (protocole, stratégie,
  session timeout), et les cartes Accès et Équipe. Un groupe share n'a pas de volet Description.
- **Retard** : deux vues, **Carte** et **Trajectoire**.
  - La **Carte** est une radiographie du retard selon sept axes : membre, machine, rack client, sous-réseau, broker, rack du broker
    et topic. Elle s'ouvre sur l'axe le plus parlant, avec une phrase de tête comme « 100 % du retard sur la machine X, pour 27 % de
    la charge », et liste les axes qui n'ont qu'une valeur (ils n'expliquent rien). Sans retard, elle compare la part des partitions
    à la part du débit lu. Quand aucune valeur ne se détache, elle le dit. Deux formes : **Carte** et **Tableau** ; « Regrouper par »
    change l'axe.
  - La **Trajectoire** met sur un même axe de temps le débit produit et le débit lu, le retard, l'âge du plus vieux message non
    lu, la projection (rattrape ou diverge) et les couloirs de rétention. Les partitions dans le temps sont regroupées par le même
    axe. Au-delà de la rétention, le retard s'écrit en messages et la perte est dite.
- **Membres** : deux vues. La **Chaîne** suit la donnée de la machine au membre, à la partition et au broker. La **Répartition**
  donne la part que porte chaque membre face à la part équitable, et marque la part égale. Les groupes qui s'assignent eux-mêmes
  leurs partitions sont reconnus, et jugés sur leurs positions.
- **Réglages** : « Qui y a accès » (les ACL qui touchent le groupe, comme Kafka les calcule), les règles d'alerte qui le
  surveillent avec un lien pour en créer une, et un lien vers les positions enregistrées.
- **Historique** : les commits (**Barres** ou **Tableau**), les rééquilibrages en entier (**Ruban**) et les événements ; les
  dates exactes viennent du topic interne des offsets quand Koncierge peut le lire, sinon des captures, et l'écran dit lesquelles.

## Époque et cible (protocole consumer)

Sur un groupe du protocole `consumer` (Kafka 4.x), l'onglet **Membres** montre une carte par membre : son **époque** face à
celle du groupe, et sa **cible**, l'affectation décidée pour lui par le groupe. Trois sortes de partitions : tenues et gardées, **à
rendre** (tenues, plus dans la cible) et **attendues** (dans la cible, pas encore reçues). Le rail des époques place les membres
en retard à gauche de l'époque du groupe ; la ligne d'état et le résumé disent l'époque, et la tuile Équilibre dit les
partitions sans membre.

Un membre qui reste derrière l'époque de son groupe plus d'une minute lève `group_member_lagging` (À surveiller) : le verdict
devient « À surveiller » et « Que faire ? » nomme le membre, avec un raccourci « Membre ↗ ». Un rééquilibrage normal dure
quelques secondes et ne lève rien ; un membre qui attend seulement des partitions n'est pas en retard. Le problème s'affiche,
mais ne notifie pas par défaut (il est dans `alerts.exclude`). L'API rend `lagging` (identifiant du membre, date du premier
relevé qui l'a vu en retard), et chaque membre en retard porte `to_give_up`, les partitions qu'il doit encore rendre : le broker
ne lui en rapporte que celles qu'il garde, donc c'est déduit de la dernière affectation que la collecte l'a vu tenir à jour, moins sa
cible (absent si Koncierge a démarré pendant le rééquilibrage).

Un groupe `classic` ou un share group n'a ni époque ni cible : l'écran le dit et ne dessine rien.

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
