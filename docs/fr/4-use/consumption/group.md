# Un consumer group

La page d'un consumer group : six onglets, **Activité**, **Description**, **Retard**, **Membres**, **Réglages** et
**Historique**. Elle s'ouvre sur Activité. Un share group n'a que Retard, Réglages et Historique.

## Ce que l'écran montre

- **Activité** : un seul dessin sur une échelle de temps, la période puis les 6 heures à venir, estimées : le débit produit et
  lu avec le retard entre les deux, les topics lus, les membres par machine, les partitions et le réservoir des non lus.
- **Description** : ce qu'il est (membres, protocole et stratégie, session, validation des positions, équipe, comptes), puis
  le topic lu, les partitions et leurs brokers par rack, le coordinateur, et les machines avec leurs membres.
- **Retard** : **Retard par** **Machine**, **Membre**, **Rack client**, **Broker**, **Rack broker**, **Sous-réseau** ou
  **Topic**, en **Dessin** ou en **Tableau**. L'onglet s'ouvre sur l'axe qui explique le retard et dit, pour chaque valeur, sa
  part du retard face à sa part de la charge. Les chiffres disent s'il se résorbe et la marge avant une perte.
- **Membres** : le **Travail compté en** **Messages** ou en **Partitions**, en **Dessin** ou en **Tableau** : brokers, membres,
  leurs partitions, et la part de chacun face à la part égale.
- **Réglages** : **Alertes** (la règle qui sonne, celles qui veillent, celles qui sont coupées ici) ou **Accès** (les ACL qui
  le touchent, comme Kafka les calcule). L'interrupteur « critique » le met en tête des listes.
- **Historique** : les rééquilibrages, les membres, les alertes et les gestes, les commits et le retard sur le même temps, en
  **Dessin** ou en **Tableau**. **Montrer** choisit les lignes. Les dates exactes viennent du topic interne des offsets quand
  Koncierge peut le lire, sinon des relevés.

## Époque et cible (protocole consumer)

Sur un consumer group du protocole `consumer` (Kafka 4.x), **Membres** dit pour chaque membre son **époque** face à celle du
consumer group, et les partitions qu'il doit rendre (tenues, plus dans sa cible) ou qu'il attend. Un membre qui reste en retard
d'époque plus d'une minute lève `group_member_lagging` (À surveiller) et « Que faire ? » le nomme. Un rééquilibrage normal ne
lève rien, et un membre qui attend seulement des partitions n'est pas en retard. L'alerte ne notifie pas par défaut (elle est
dans `alerts.exclude`). Les partitions à rendre sont déduites de la dernière affectation vue à jour ; elles restent inconnues si
Koncierge a démarré pendant le rééquilibrage. Un consumer group `classic` n'a ni époque ni cible.

## Deux grandeurs, jamais mélangées

L'**âge du plus ancien non lu** est borné par ce qui a été observé : la borne haute reste ouverte (« plus de… ») plutôt que
fausse. Le **rattrapage estimé** est le temps de lire ce qui attend pendant que le topic continue d'être écrit.

## Ce que tu peux faire

En haut de la page, chacune avec un aperçu par partition : **Repositionner** (début ou fin du log, offset, date, relatif),
**Aligner** sur une autre position, **Préparer un consumer group neuf** (bouton « Dupliquer » : vide et positionné, l'original
n'est pas touché), **Transférer la lecture** vers un consumer group arrêté, et **Supprimer** (les offsets, **Nettoyer** les
autres lecteurs de ses topics, ou le consumer group). Sur une partition, dans Retard : la repositionner ou 
**Sauter le message bloquant…**. Sur la page d'un consumer group qui lit un topic, **Purger jusqu’à sa position**.

Une écriture sur les positions ou une suppression s'annule depuis le [Journal](../operations/journal.md) : **Restaurer** sur sa
ligne. Sans le droit, l'écran dit « Droit manquant ».

## Raccourcis

Une machine, un broker ou un topic du dessin mène à sa page ; la colonne de droite ouvre les messages à partir d'un instant et
crée une alerte.

## Voir aussi

- [Consumer groups](groups.md)
- [Messages](../data/messages.md)
- [Journal](../operations/journal.md)
- [Un consumer group prend du retard](../../5-journeys/group-falls-behind.md)
