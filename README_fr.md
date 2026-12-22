*(English version: [README.md](README.md))*

<h1 align="center">Koncierge</h1>
<h3 align="center">L'assistant SRE pour Kafka</h3>

<p align="center">
  <a href="https://github.com/gnocent/koncierge/releases"><img src="https://img.shields.io/github/v/release/gnocent/koncierge?include_prereleases" alt="Release"></a>
  <img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="Licence Apache 2.0">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27">
  <img src="https://img.shields.io/badge/Kafka-3.9%20%7C%204.x-231F20?logo=apachekafka&logoColor=white" alt="Kafka 3.9 et 4.x">
</p>

<p align="center"><b>Koncierge surveille vos clusters Kafka, vous dit sur quoi vous concentrer, explique pourquoi et vous laisse agir.<br>
Un seul binaire, rien d'autre à installer.</b></p>

<p align="center"><img src="docs/assets/home-fr.png" alt="Le parc des clusters : la santé de quatre clusters d'un coup d'œil, et les points d'attention"></p>

Un cluster Kafka est vivant. Les messages arrivent, traversent les brokers, s'accumulent ou s'écoulent ; des consumer groups
prennent du retard puis le rattrapent, des partitions changent de leader, des disques se remplissent. Koncierge le montre
ainsi, et il sait ce qui mérite votre attention.

<p align="center"><img src="docs/assets/flux-fr.gif" alt="Le flux des messages, des producteurs aux topics puis aux consumer groups, animé au débit réel"></p>

<p align="center"><i>Le chemin des messages, animé au débit réel : des rubans dont la largeur dit le débit et la couleur ce qui ne va pas,
d'une famille de topics jusqu'à la partition.</i></p>

## Pourquoi Koncierge

- **Vivant et incarné.** Des flux animés au débit réel, l'infrastructure dessinée là où elle vit, des treemaps, des heatmaps
  dans le temps et des mini-courbes à côté de chaque chiffre. Chaque vue rejoue les 15 derniers jours.
- **Le savoir-faire Kafka intégré.** Il repère ce qui compte sans centaines de règles à écrire : des partitions en danger, un
  groupe sur le point de perdre des messages, un disque plein dans la semaine, un rack dont la perte ferait mal. Chaque problème
  vient avec ses preuves, une explication et l'action à mener, que vous lancez depuis le même écran avec un aperçu, une
  confirmation et une trace.
- **Un assistant IA intégré.** Donnez-lui accès à un LLM et posez vos questions en langage courant, au clavier ou à la voix
  (un modèle local de transcription, [dictée](docs/fr/4-use/voice-dictation.md)) : il répond avec les
  chiffres du cluster et ouvre le bon écran.
- **Ouvert.** API REST, accès MCP pour vos propres assistants, export des métriques et des événements vers OTLP et
  Elasticsearch, alertes par webhook (Teams, Mattermost ; en-têtes secrets, TLS) ou par courriel, une page Prometheus `/metrics` qui peut porter l'état de Kafka derrière un jeton,
  et la connexion par comptes locaux, LDAP ou [OpenID Connect](docs/fr/3-configure/oidc-sign-in.md).
- **Un seul binaire.** Collecte, stockage local, interface web et API : rien d'autre à installer.
- **Aucune télémétrie.** Aucune vérification de mise à jour, rien chargé chez un tiers : [sécurité et confiance](docs/fr/1-understand/security-and-trust.md).

Pensé pour ceux qui exploitent Kafka : administrateurs, SRE et utilisateurs avancés.

## Un aperçu

**Le tour en deux minutes** : [voir la vidéo](https://github.com/gnocent/koncierge/releases/download/v0.42.0/koncierge-demo-fr.mp4), tournée sur la démo simulée.

**Un cluster, tel qu'il est.** Racks, machines, brokers, disques et partitions, avec les risques d'abord.

<p align="center"><img src="docs/assets/physical-fr.png" alt="La vue physique d'un cluster : racks, brokers, disques et leurs risques"></p>

**Cinq menus, cinq questions.**

| Menu | Il répond à |
|---|---|
| Vue physique | Où sont les machines, les brokers et les réplicas, et qu'est-ce qui est en danger ? |
| Données | Qu'est-ce qui est stocké : familles de topics, topics, messages, schémas ? |
| Consommation | Qui lit quoi, avec quel retard, par quels flux ? |
| Exploitation | Qu'est-ce qui va mal, ce qui s'est passé, ce qui est en cours ? |
| Organisation | Qui possède quoi, qui peut faire quoi ? |

**Un seul dessin dans le temps, pour chaque objet.** Pour un topic : ce qu'il reçoit et ce que ses consumer groups lisent, le retard
étant l'écart entre les deux ; qui le lit, partition par partition, et à quel point il est rempli. Le même dessin existe pour un
consumer group, un broker, un rack et une machine.

<p align="center"><img src="docs/assets/topic-fil-fr.png" alt="La première vue d'un topic : débits produit et lu dans le temps avec le retard entre les deux, ses consumer groups, ses partitions et sa taille"></p>

**Un tableau à vous.** Dites ce que vous voulez surveiller, au clavier ou à la voix, puis déplacez et retaillez les blocs à la main, ou ajoutez et modifiez un bloc depuis un menu.
Quinze dessins, dont les topics en treemap, les racks et leurs brokers, le fil d'un topic et les jours qui restent avant qu'un disque soit
plein ; chaque changement s'annule. [Mon tableau](docs/fr/4-use/dashboard.md) dit comment.

<p align="center"><img src="docs/assets/dashboard-menu-fr.gif" width="760" alt="Le menu d’ajout du tableau : un topic, une mesure et une durée, le dessin en aperçu, puis le bloc posé"></p>

**Demandez à l'assistant.** Une question en langage courant, tapée ou [dictée mains libres](docs/fr/4-use/voice-dictation.md), une réponse avec les chiffres du cluster et un graphique, ou un tableau entier construit pour vous.

<p align="center"><img src="docs/assets/assistant-fr.gif" width="760" alt="L'assistant répond à une question avec les chiffres du cluster et un graphique, puis construit un tableau entier"></p>

**Ce qui ne sert plus, ce qui a dévié.** [Ménage](docs/fr/4-use/operations/cleanup.md) liste les topics et les consumer groups sans signe de
vie et dépose leur suppression en approbation ; [Contrôles](docs/fr/4-use/operations/config-checks.md) montre les réglages qui diffèrent du reste du cluster.

Site : <https://koncierge.dev>

## Essayer en une minute

Pas besoin de Kafka : un cluster simulé est livré avec le binaire.

1. **Récupérer le binaire** : téléchargez l'archive de votre système dans la [page des releases](https://github.com/gnocent/koncierge/releases) (Linux, macOS,
   Windows ; amd64 et arm64), ou compilez-le avec Go 1.27 (`make build`, l'interface est déjà construite).
2. **Écrire une configuration et le lancer :**

```bash
cat > koncierge.yaml <<'YAML'
auth:
  mode: none
clusters:
  - id: demo
    name: Démo
    sim: demo
    sim_replay: 15m
    sim_speed: 30
YAML
./koncierge serve -config koncierge.yaml      # bin/koncierge après make build, koncierge.exe sous Windows
```

Le mode `none` n'est accepté ici que parce que le serveur écoute sur `127.0.0.1`, son adresse par défaut : ailleurs, Koncierge
refuse de démarrer sans authentification.

Ouvrir <http://127.0.0.1:8090>. Pour le tour complet, quatre clusters simulés et quinze jours d'incidents, lancer
`recette/demo-video.sh` (Node.js est nécessaire pour construire l'interface).

**Sur de vrais brokers** : le [labo Docker](docs/fr/2-install/lab.md) démarre trois brokers Kafka sur votre poste et
permet de provoquer quatre incidents (un groupe qui décroche, un broker qui tombe, un disque qui se remplit, un topic posé
sur deux brokers sur trois), chacun avec son retour, pour comparer avec ce que montre Koncierge. `lab/scenario.sh up-all`
lance aussi Koncierge lui-même dans un conteneur : rien à installer d'autre que Docker.

## Documentation

| | |
|---|---|
| [Comprendre](docs/fr/1-understand/README.md) | comment ça marche, ce que ça fait, échelle, limites |
| [Installer](docs/fr/2-install/README.md) | prérequis, premier lancement, ajouter un cluster, se connecter, déployer |
| [Paramétrer](docs/fr/3-configure/README.md) | réglages, alertes, sécurité, masquage, schémas, Connect, métriques |
| [Utiliser](docs/fr/4-use/README.md) | les cinq menus, une fiche par écran, l'assistant, le voyage dans le temps |
| [Parcours](docs/fr/5-journeys/README.md) | par profil et par situation : où regarder, que faire |
| [Référence](docs/fr/reference/README.md) | API REST, outils MCP, configuration complète |

## État

Version 0.57, une bêta, vérifiée par ses suites de tests (Go et interface) sur un simulateur et sur des labos Docker ; le dernier
passage complet au banc de 12 brokers date de la version 0.34, celui de la suite d'interface entière de la version 0.54. Koncierge n'a pas encore tourné sur un cluster de production :
[limites](docs/fr/1-understand/limits.md) dit ce qui reste à voir, et les [releases](https://github.com/gnocent/koncierge/releases)
disent ce que chaque version a apporté.

## La suite

- Un assistant qui ajoute un cluster pas à pas : un accueil sans cluster, les adresses, la sécurité broker par broker, les droits, les métriques, le nom, puis l'ajout avec relance automatique.
- Une courte vidéo par cas d'usage, tournée sur le labo.

Des versions petites et fréquentes. Vos retours sont bienvenus : les [discussions](https://github.com/gnocent/koncierge/discussions)
pour les avis et les questions, les [issues](https://github.com/gnocent/koncierge/issues) pour les bugs.

## Avertissement

Koncierge est une bêta. Malgré le soin apporté (un aperçu, une confirmation et une trace pour chaque action, des approbations,
des garde-fous qui refusent d'agir sur une lecture qu'ils ne peuvent pas confirmer), il n'a jamais tourné sur un cluster de
production.

- **Utilisation à vos risques.** Il est fourni sans aucune garantie (articles 7 et 8 de la [licence](LICENSE)) : l'auteur
  n'est pas responsable des dommages causés à vos clusters ou à vos données.
- **Actions désactivées par défaut.** Rien ne modifie un cluster tant que `actions.enabled` n'est pas activé. Essayez-les
  d'abord sur un cluster que vous pouvez vous permettre de casser.
- **Aucun engagement.** Ni correctif de sécurité, ni correction de défaut, ni nouvelle fonction ne sont promis, ni aucun délai.
- **Développé avec l'IA.** L'auteur a écrit la spécification et le cadrage, dirigé le travail et vérifié le résultat ; le code
  lui-même a été écrit par une IA, et toutes ses lignes n'ont pas été relues par un humain. Comment c'est vérifié, et ce que les tests ne couvrent pas :
  [sécurité et confiance](docs/fr/1-understand/security-and-trust.md).

## Soutenir le projet

Koncierge est gratuit. Le faire vivre et évoluer a un coût, l'IA comprise. S'il vous est utile, vous pouvez
[le soutenir](https://github.com/sponsors/gnocent).

## Licence

Copyright © 2026 GNocent. Distribué sous [licence Apache 2.0](LICENSE). Contribuer : [développer](docs/fr/develop.md).
