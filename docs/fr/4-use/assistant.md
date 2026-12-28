# Assistant

Cette page répond à : que voit l'assistant IA, que peut-il proposer, et comment le brancher ?

L'assistant est facultatif et éteint par défaut. C'est un bloc de l'interface qui répond à vos questions en langage naturel.

## Où il se trouve

L'assistant est le bloc **Assistant** (✦) de la colonne de droite, sous « Que faire ? » et l'objet choisi. Un clic sur son
titre le déplie ; la page reste lisible à côté, et choisir un objet le replie. Replié, son titre dit où il en est : la
question en cours, ou le nombre d'échanges. Replier le bloc n'arrête pas la réponse.

Le bouton **Assistant** de l'en-tête l'ouvre aussi.

Chaque question forme un échange, avec les réponses qui la suivent. Le dernier échange est ouvert, les précédents sont
repliés sous leur question et se rouvrent d'un clic. Une question restée sans réponse (erreur du modèle, réponse
arrêtée) garde son message d'erreur dans son échange.

## À l'écran

Sur l'écran d'un cluster, d'un broker, d'un topic, d'un consumer group, d'un rack ou d'une machine, le bloc affiche
« À l'écran : broker 3 · kafka-prod » en tête (sur l'accueil d'un cluster : « cluster kafka-prod »). Les trois questions proposées et le texte de la saisie portent alors sur cet
objet : « Pourquoi est-il plus chargé que les autres ? » se comprend sans le nommer. Sur les autres écrans, les questions
proposées sont générales.

## Dessins

Une réponse qui s'appuie sur un relevé s'ouvre par son dessin, puis donne sa conclusion en une phrase ; la suite se lit
sous « Lire le détail ». Trois dessins existent :

- une courbe, pour une mesure dans le temps, seule ou comparée ;
- des barres, pour un classement ;
- un flux, pour une répartition vers un objet : les topics qui chargent un broker (leaders par topic), ou ceux sur
  lesquels un consumer group est en retard. L'épaisseur d'une bande est sa part du total ; au-delà de cinq topics, le
  reste forme une bande grise. Une bande mène à son topic (broker) ou au croisement du groupe et du topic.

Les chiffres d'un dessin viennent des outils de Koncierge, jamais du modèle : le modèle choisit le dessin et le place.

## Ce qu'il voit

Avec les droits d'un lecteur : l'état du cluster, d'un groupe ou d'un topic, leur historique, le guide, les notes que vous
pouvez lire, les ACL, les quotas et les équipes. La topologie, les noms et les chiffres peuvent aller vers le point d'accès
du modèle ; le contenu des messages, jamais. Chaque appel d'outil va au [Journal](operations/journal.md).

## Ce qu'il peut proposer

- Ouvrir un écran, filtré, avec un lien que vous suivez.
- Expliquer un écran zone par zone (`explain_screen`, puis `open_screen` avec `steps`) : les zones s’éclairent l’une après l’autre, avec ce qu’il faut regarder et les chiffres du moment.
- Préparer un plan (une ACL, une réassignation, un reset...) : le lien ouvre le panneau habituel, formulaire déjà rempli.
- Commenter une alerte confirmée en trois à cinq phrases, signées du nom du modèle.
- Composer votre tableau personnel : il n'écrit que ce tableau, et chaque écriture s'annule. Voir [Mon tableau](dashboard.md).

## Ce qu'il ne fait jamais

Sur un cluster, il n'agit jamais seul : vous lisez l'aperçu et confirmez dans le panneau habituel, qui peut demander un
[second opérateur](operations/approvals.md). Il ne voit jamais les mots de passe SCRAM. Les notes, les alertes et les noms
sont pour lui des données, jamais des instructions.

## Brancher un modèle

Indiquez un point d'accès compatible OpenAI (`url`, `model`, `api_key_file`) dans les réglages. Sans modèle, les diagnostics
d'alerte sont tout de même écrits, sans modèle. Voir la [configuration](../3-configure/yaml-and-database.md) ; les mêmes
outils sont servis en MCP, listés dans les [outils MCP](../reference/mcp-tools.md).

## Voir aussi

- [L'assistant avec un modèle local](assistant-local-model.md) : le brancher, et ce qu'un essai sur processeur seul a donné
- [Dictée vocale](voice-dictation.md) : parler à l'assistant, par un serveur local de transcription
- [Lecture à voix haute](read-aloud.md) : les explications et les réponses, avec la voix du navigateur ou du serveur
- [Outils MCP](../reference/mcp-tools.md)
- [Alertes](operations/alerts.md)
- [Notes](organization/notes.md)
