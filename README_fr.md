<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo.svg" width="96" alt="">
  </picture>
</p>

<h1 align="center">Koncierge</h1>
<h3 align="center">L'assistant SRE pour Kafka</h3>

<p align="center"><a href="README.md">English version</a></p>

<p align="center">
  <a href="https://github.com/gnocent/koncierge/releases"><img src="https://img.shields.io/github/v/release/gnocent/koncierge?include_prereleases" alt="Release"></a>
  <img src="https://img.shields.io/badge/License-Apache_2.0-blue.svg" alt="Licence Apache 2.0">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27">
  <img src="https://img.shields.io/badge/Kafka-3.9%20%7C%204.x-231F20?logo=apachekafka&logoColor=white" alt="Kafka 3.9 et 4.x">
</p>

<p align="center"><b>Un cluster Kafka est vivant. Koncierge le montre ainsi.</b></p>

<p align="center">Un seul binaire, à la fois collecteur, base historique, outil de supervision et de gestion de vos clusters Kafka.<br>Il alimente aussi votre observabilité et s'intègre à vos outils, même sans son interface.</p>

<p align="center"><img src="docs/assets/home-fr.png" alt="Le parc des clusters : la santé de chaque cluster d'un coup d'œil, et les points d'attention"></p>

<p align="center"><img src="docs/assets/flux-fr.gif" alt="Un retard suivi jusqu'à sa cause : tous les flux du cluster, un topic isolé d'un clic, ses partitions par rack, puis les consumers qui ne suivent pas"><br><i>Un retard suivi jusqu'à sa cause en trois clics : tous les flux, un topic, ses partitions, les consumers qui ne suivent pas.</i></p>

## Pourquoi Koncierge

- **Vivant.** Flux animés, infrastructure dessinée, treemaps et heatmaps ; chaque vue rejoue jusqu'à 15 jours.
- **Le savoir-faire Kafka intégré.** Les problèmes repérés sans règle à écrire, avec leurs preuves et l'action prête à lancer.
- **Un assistant IA.** Vos questions en langage courant, au clavier ou à la voix ; il répond avec les chiffres et construit vos tableaux.
- **Il s'explique.** Un bouton éclaire chaque écran principal zone par zone et dit quoi regarder, à voix haute si vous voulez.
- **Autonome et ouvert.** Sa propre collecte et sa propre base, sans observabilité préalable ; export OTLP, Elasticsearch et Prometheus, API REST, MCP, webhooks, LDAP et OpenID Connect.
- **Simple à installer.** Un seul binaire, rien d'autre à déployer ; il tourne aussi sur un réseau fermé (air-gapped).

## Un aperçu

<p align="center"><img src="docs/assets/physical-fr.png" alt="La vue physique d'un cluster : racks, brokers, disques et leurs risques"><br><i>Un cluster tel qu'il est : racks, machines, brokers et disques, les risques d'abord.</i></p>

<p align="center"><img src="docs/assets/writes-fr.png" alt="Des écritures lentes : dans chaque broker, où part le temps d'une écriture, et le broker dont les autres attendent les copies"><br><i>Des écritures lentes : où part le temps, quel broker fait attendre les autres, et quoi vérifier d'abord.</i></p>

<p align="center"><img src="docs/assets/topic-fr.png" alt="La description d'un topic : ses producteurs, ses partitions rack par rack et broker par broker, les consumer groups qui le lisent et leur retard"><br><i>Un topic en un dessin : qui écrit, où est posée chaque partition, qui lit et avec quel retard.</i></p>

<p align="center"><img src="docs/assets/security-fr.png" alt="Les droits par équipe : les comptes de chaque équipe face aux topics de chaque équipe, un ruban pour écrire, un pour lire, et ce que tout compte peut lire"><br><i>Qui peut toucher aux topics de qui : les droits par équipe, par compte ou par certificat, et ce que tout compte peut lire.</i></p>

<p align="center"><img src="docs/assets/explain-fr.gif" width="760" alt="Le bouton « Expliquer » : l'écran s'assombrit, une zone s'éclaire à la fois, une bulle dit ce que c'est et quoi regarder"><br><i>Vous découvrez Kafka, ou l'écran ? Il s'explique, une zone à la fois. <a href="https://github.com/gnocent/koncierge/releases/download/v0.62.0/koncierge-visite-fr.mp4">La visite guidée en vidéo</a>, deux minutes, avec une voix de synthèse.</i></p>

<p align="center"><img src="docs/assets/dashboard-menu-fr.gif" width="760" alt="Le menu d'ajout du tableau : un objet, une mesure, le dessin en aperçu, puis le bloc posé"><br><i>Un tableau à vous : vingt-huit dessins, ajoutés depuis un menu ou demandés à l'assistant.</i></p>

<p align="center"><img src="docs/assets/assistant-fr.gif" width="760" alt="L'assistant répond avec les chiffres du cluster et un graphique, puis ajoute les blocs demandés au tableau"><br><i>L'assistant : une question, une réponse chiffrée, ou des blocs ajoutés à votre tableau.</i></p>

<p align="center"><img src="docs/assets/wizard-fr.png" width="760" alt="L'assistant d'ajout d'un cluster : chaque broker testé, rack par rack"><br><i>Ajouter un cluster pas à pas : chaque broker testé, rack par rack.</i></p>

## Essayer en une minute

Pas besoin de Kafka : un cluster simulé est livré avec le binaire.

1. Téléchargez l'archive de votre système dans les [releases](https://github.com/gnocent/koncierge/releases) (Linux et macOS, amd64 et arm64 ; Windows, amd64).
2. Lancez-le :

```bash
printf 'auth:\n  mode: none\n' > koncierge.yaml
./koncierge serve -config koncierge.yaml
```

3. Ouvrez <http://127.0.0.1:8090> : l'accueil propose le cluster simulé en un clic, ou l'assistant pour brancher le vôtre.

Labo Docker, démo complète, déploiement : [Installer](docs/fr/2-install/README.md).

## Documentation

| | |
|---|---|
| [Comprendre](docs/fr/1-understand/README.md) | comment ça marche, ce que ça fait, échelle, limites |
| [Installer](docs/fr/2-install/README.md) | prérequis, premier lancement, ajouter un cluster, déployer |
| [Paramétrer](docs/fr/3-configure/README.md) | réglages, alertes, sécurité, masquage, schémas, Connect, métriques |
| [Utiliser](docs/fr/4-use/README.md) | les cinq menus, une fiche par écran, le tableau, l'assistant |
| [Parcours](docs/fr/5-journeys/README.md) | par profil et par situation : où regarder, que faire |
| [Référence](docs/fr/reference/README.md) | API REST, outils MCP, configuration complète |

## État

Version 0.63, une bêta : vérifiée par ses tests sur un simulateur et des labos Docker, jamais encore sur un cluster de production
([limites](docs/fr/1-understand/limits.md)). Vos retours : [discussions](https://github.com/gnocent/koncierge/discussions) et [issues](https://github.com/gnocent/koncierge/issues).

## Avertissement

- **À vos risques.** Fourni sans aucune garantie (articles 7 et 8 de la [licence](LICENSE)) ; l'auteur n'est pas responsable des dommages à vos clusters ou à vos données.
- **Actions désactivées par défaut.** Rien ne modifie un cluster tant que `actions.enabled` n'est pas activé.
- **Aucun engagement** de correctif, de fonction ni de délai.
- **Développé avec l'IA**, sous la direction et la vérification de l'auteur : [sécurité et confiance](docs/fr/1-understand/security-and-trust.md).

## Soutenir et licence

Koncierge est gratuit ; vous pouvez [le soutenir](https://github.com/sponsors/gnocent). Copyright © 2026 GNocent, [licence Apache 2.0](LICENSE). Contribuer : [développer](docs/fr/develop.md).
