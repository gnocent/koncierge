# Utiliser Koncierge

Comment les écrans sont organisés, et où trouver ce que vous cherchez.

Chaque cluster s'ouvre sur cinq menus, un par question que l'on pose à un cluster Kafka. Chaque menu est une rangée d'écrans ;
chaque écran montre une chose par un dessin (blocs, flux, cartes, courbes) et propose un tableau des mêmes chiffres quand vous
voulez des nombres.

## Les cinq menus

| Menu | Il répond à | Dossier |
|---|---|---|
| Vue physique | Où sont les machines, les brokers et les réplicas, et qu'est-ce qui les distingue ? | [physical/](physical/README.md) |
| Données | Qu'est-ce qui est stocké : familles de topics, topics, messages, schémas ? | [data/](data/README.md) |
| Consommation | Qui lit quoi, avec quel retard, par quelles applications et quels connecteurs ? | [consumption/](consumption/README.md) |
| Exploitation | Qu'est-ce qui va mal, ce qui s'est passé, ce qui est en cours, ce qui attend une approbation ? | [operations/](operations/README.md) |
| Organisation | Qui possède quoi, qui peut faire quoi, que sait-on à ce sujet ? | [organization/](organization/README.md) |

## En dehors des menus

| Écran | Il répond à | Page |
|---|---|---|
| Parc des clusters | Quel cluster a besoin de moi en premier ? | [home.md](home.md) |
| Réglages | Que puis-je changer depuis l'interface ? | [settings.md](settings.md) |
| Journal d'audit | Qui a fait quoi, sur n'importe quel cluster ? | [audit.md](audit.md) |
| Courrier | Quels courriers je prépare, lesquels sont partis ? | [mail.md](mail.md) |

## Ce que tous les écrans partagent

- **La barre du temps.** Chaque vue a sa date dans son adresse. La barre du bas rejoue le passé, et un lien rouvre la même vue à
  la même date. La frise au-dessus couvre les 15 derniers jours. Voir [time-travel.md](time-travel.md).
- **Les vues.** Un écran offre souvent plusieurs dessins des mêmes données (blocs, temps, tableau...) en bascule. Le tableau est
  toujours là quand il vous faut des chiffres exacts.
- **Les raccourcis entre axes.** Un objet mène à ses autres vues : un topic à ses consommateurs, un consumer group aux topics
  qu'il lit, un broker à la machine qui l'héberge, et retour. Le petit pictogramme de l'onglet d'arrivée les signale ; un clic
  dans une vue reste dans cette vue.
- **Le panneau de droite.** Un clic sur un bloc, une ligne ou un nœud ouvre son détail dans la colonne de droite, avec les
  chiffres, une courbe et les moyens d'aller plus loin. On ne quitte pas l'écran.
- **La barre d'actions.** Les actions de l'écran sont dans une barre fixe. Un geste qui écrit dans Kafka passe toujours par
  trois étapes : un aperçu qui montre ce qui va changer sans rien écrire, une confirmation (pour les gestes destructifs, le nom
  à retaper), et une trace dans le journal des actions. Là où le cluster l'exige, un second opérateur doit d'abord approuver
  (voir [exploitation](operations/README.md)).
- **L'assistant.** Un panneau de discussion facultatif qui lit les mêmes données et prépare des plans que vous confirmez. Voir
  [assistant.md](assistant.md).

## Voir aussi

- [Voyager dans le temps](time-travel.md)
- [Mon tableau](dashboard.md)
- [L'assistant](assistant.md)
- [L'assistant avec un modèle local](assistant-local-model.md)
- [Dictée vocale](voice-dictation.md)
- [Parcours par situation](../5-journeys/README.md)
