# Alertes

Cette page répond à : qu'est-ce qui sonne sur ce cluster, et qui s'en occupe ?

## Ce que l'écran montre

Une alerte s'ouvre quand un problème dure plus longtemps que le délai réglé, et se ferme quand le problème disparaît. Il y a
une alerte par problème, jamais une par partition. Quatre onglets :

- **En cours** : les alertes ouvertes, les plus graves d'abord, avec l'objet, ce qui est mesuré, l'heure d'ouverture et qui
  s'en occupe. La ligne **Envois** dit où elles partent.
- **Historique** : ce qui a sonné sur la période, sur une frise avec les événements, les opérations et les gestes du même moment.
- **Règles** : chaque règle face à son seuil, calme ou sonnante, à toi ou livrée, et celles qui n'alertent pas.
- **Canaux** : qui est prévenu, de quoi, et est-ce que ça part (voir plus bas).

En cours et Historique se lisent en **Dessin** ou en **Tableau**.

Dans la colonne de droite, l'alerte choisie donne sa mesure, sa gravité, ses objets, puis **Diagnostic et remède** : la cause
probable, ce qu'il faut vérifier et le correctif. Une alerte qui suit la perte d'un broker, d'une machine ou d'un rack est liée
à celle venue en premier : c'est une coïncidence de temps et de lieu, pas une cause prouvée.

## Canaux

Chaque canal (courriel ou webhook, commun ou d'une équipe) montre la gravité à partir de laquelle il entend, son rappel, son
adresse et ce qui est parti en 7 jours. Au-delà de cinq canaux, chacun tient sur une ligne. Un canal en panne dit la cause,
les alertes qui attendent et, à part, ce qui est abandonné : alertes, demandes d'approbation et événements. Un canal n'est en service que si quelque chose en est parti
ou si un essai a réussi. Les envois sont ceux de tous les clusters que tu opères ; sans aucun, seuls les réglages se lisent.
Quand leur relecture échoue, l'écran garde la dernière lecture, la date, et ne montre plus de vert. Sans canal, l'écran donne les trois façons d'en ouvrir un.

La colonne de droite décrit le canal choisi : son état, **Envoyer un essai** (opérateurs), le dernier essai, la forme d'un
webhook, ses en-têtes et son plafond par heure. Seul un super administrateur change la gravité, le rappel, la forme, le
plafond et l'adresse publique ; c'est appliqué sans redémarrage. Sous le dessin : le délai au pire, d'un seuil franchi au
message, avec la règle la plus longue quand elle le fait. Ce qui dépasse le plafond d'un canal attend la fin de l'heure. **Tableau** met les canaux en lignes.

## Ce que tu peux faire

- Prendre une alerte avec **Je m’en occupe** et un mot : elle reste ouverte tant que le problème dure.
- Couper les envois : **Sourdine 1 h** sur tout le cluster, ou **Ajouter un silence**. **Tout vu** marque les alertes comme lues.
- Opérateurs : **Nouvelle règle**, **Modifier** une règle, l'éteindre, ou la **Mettre en silence**.
- Filtrer par objet ou règle, et par gravité ou prise en charge sous le dessin.

Rien n'est écrit sur le cluster sans ton clic sur une action préparée.

## Raccourcis

La colonne de droite ouvre la règle, les [événements](events.md) au même moment, l'objet de l'alerte avec ses autres vues, et les
**Canaux** d'alerte. Pour des [écritures lentes](../physical/slow-writes.md), **Vue physique** ouvre la carte sur le broker en cause.

## Voir aussi

- [Alertes et seuils](../../3-configure/alerts-and-thresholds.md)
- [Alertes du journal](../../3-configure/journal-alerts.md)
- [Un groupe prend du retard](../../5-journeys/group-falls-behind.md)
