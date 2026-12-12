# Alertes

Cette page répond à : quels problèmes sont ouverts sur ce cluster, et que regarder en premier ?

## Ce que l'écran montre

Une alerte s'ouvre quand un problème dure plus longtemps que le délai réglé, et se ferme quand le problème disparaît. Il y a
une alerte par problème, jamais une par partition. L'écran a quatre volets :

- **En cours** : les alertes ouvertes, les plus graves d'abord. Indicateurs en haut : En cours (avec combien sont graves),
  Non vues, Prises en charge, Closes depuis ma dernière visite, Résorbées seules, Sous silence, Canaux en échec.
- **Historique** : les alertes qui se sont fermées.
- **Règles** : les seuils, durées et silences de ce cluster. Ici on suit les alertes, on ne les définit pas.
- **Canaux** : où vont les notifications (webhook, mail), et si elles aboutissent.

## Comment lire

Chaque carte se déplie : le diagnostic (la cause probable en une phrase et les chiffres qui la fondent, avec des liens vers
les écrans qui les montrent), le déroulé (qui a été prévenu, qui l'a vue ou prise en charge) et « Que faire ? » (quoi vérifier,
le contournement, le correctif durable). Une alerte qui suit la perte d'un broker, d'un hôte ou d'un rack est rangée sous celle
qui est venue en premier : le lien est une coïncidence de temps et de lieu, jamais une cause prouvée. Si un modèle d'assistant
est réglé, un court commentaire suit le diagnostic.

Vues : **Frise** (cartes) ou **Tableau**. Filtres : statut (Non vues, Vues, Prises en charge), gravité (Graves, À surveiller),
objet (Topics, Consumer groups, Brokers).

## Ce que tu peux faire

- Ouvrir une carte, puis la prendre avec **Je m’en occupe** et un mot : elle reste ouverte tant que le problème dure.
- Ouvrir l'écran de l'objet concerné avec les liens du diagnostic.
- Opérateurs : écrire une règle, ou ouvrir un silence, depuis le volet Règles ; « Régler les canaux » ouvre le volet Canaux.
- Exporter le volet.

Rien n'est écrit sur le cluster sans ton clic sur une action préparée.

## Voir aussi

- [Alertes et seuils](../../3-configure/alerts-and-thresholds.md)
- [Alertes du journal](../../3-configure/journal-alerts.md)
- [Un groupe prend du retard](../../5-journeys/group-falls-behind.md)
