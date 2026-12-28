# Utiliser Koncierge

Comment les écrans sont organisés, et ce qui est vrai sur chacun.

## Les cinq menus

Chaque cluster s'ouvre sur cinq menus, un par question que l'on pose à un cluster Kafka. Chaque menu est une rangée d'écrans.

| Menu | Il répond à | Dossier |
|---|---|---|
| Vue physique | Où sont les machines, les brokers et les réplicas, et qu'est-ce qui les distingue ? | [physical/](physical/README.md) |
| Données | Qu'est-ce qui est stocké : familles de topics, topics, messages, schémas ? | [data/](data/README.md) |
| Consommation | Qui lit quoi, avec quel retard, par quelles applications et quels connecteurs ? | [consumption/](consumption/README.md) |
| Exploitation | Qu'est-ce qui va mal, ce qui s'est passé, ce qui est en cours, ce qui attend une approbation ? | [operations/](operations/README.md) |
| Organisation | Qui possède quoi, qui peut faire quoi, que sait-on à ce sujet ? | [organization/](organization/README.md) |

## En dehors des menus

| Écran | Il répond à | Page |
|---|---|---|
| Parc des clusters | Quel cluster a besoin de moi en premier ? | [home.md](home.md) |
| Réglages | Que puis-je changer depuis l'interface ? | [settings.md](settings.md) |
| Audit | Qui a fait quoi, sur n'importe quel cluster, et est-ce normal ? | [audit.md](audit.md) |
| Courriers | Qu'est-ce qui est parti, et qu'est-ce qui n'est pas arrivé ? | [mail.md](mail.md) |

## Ce que tous les écrans partagent

- **En haut**, un verdict qui répond à la question de l'écran, puis cinq chiffres au plus.
- **Une ligne de choix.** À gauche (**Vus par**, ou la question de l'écran), l'axe : ce qu'on regarde. À droite, la forme :
  **Dessin**, **Temps** ou **Tableau**, selon ce que l'écran propose.
- **Un seul champ de filtre**, sur la carte.
- **Un clic choisit, un second va plus loin.** Le premier montre l'objet à droite. Le second ne garde que lui, ou ouvre sa
  fiche : une loupe sur l'objet choisi l'annonce. Échap revient en arrière.
- **Dans le titre, l'objet d'où l'on vient** : « sur le broker 3 » quand un lien réduit l'écran à ce broker. La croix
  l'enlève.
- **La colonne de droite** : **Que faire ?** d'abord, puis l'objet choisi d'un clic, ses liens vers ses autres vues (↗),
  l'[assistant](assistant.md) quand il est réglé, et au pied **Photo**, **Annoter** et **Exporter** quand ils ont un sens.
- **En bas**, la frise du temps et **Comparer à** quand des courbes sont à l'écran. Voir [time-travel.md](time-travel.md).
- **Les octets après les messages.** Dans une bulle, un débit en messages par seconde est suivi de ses octets par seconde.
  « ≈ » : une estimation, le débit multiplié par la taille moyenne d'un message du topic. « ≥ » : il en manque une part. Rien
  quand la taille n'est pas connue : un topic compacté, ou une date passée.
- **Pas mesuré n'est pas zéro** : une zone hachurée ou un « – » veut dire que Koncierge n'a pas la mesure.
- **Ce qui écrit dans Kafka** est en haut à droite et passe par trois étapes : un aperçu qui n'écrit rien, une
  confirmation (pour un geste destructif, le nom à retaper) et une trace dans le journal. Là où le cluster l'exige, un
  second opérateur doit d'abord approuver (voir [exploitation](operations/README.md)).

## Voir aussi

- [Comprendre un écran](explain.md) : le bouton **Expliquer**, la visite guidée
- [Voyager dans le temps](time-travel.md)
- [Mon tableau](dashboard.md)
- [L'assistant](assistant.md)
- [L'assistant avec un modèle local](assistant-local-model.md)
- [Dictée vocale](voice-dictation.md)
- [Lecture à voix haute](read-aloud.md)
- [Parcours par situation](../5-journeys/README.md)
