# Ce que ça fait

Cette page répond à : que puis-je faire avec Koncierge, en quelques lignes par axe ?

Koncierge rend un cluster Kafka visible pendant qu'il vit : les données qui circulent, l'infrastructure qui les porte et ce qui a
changé dans le temps. Les cinq menus de l'interface suivent cinq axes.

## Vue physique

Racks, hôtes, brokers, disques et partitions, dessinés là où ils vivent, avec plusieurs brokers par hôte comme disposition de premier rang. Les risques
passent en premier, groupés par cause : partitions hors ligne, partitions sous le minimum d'ISR, topics exposés à la perte d'un rack, d'un hôte ou d'un
broker, disques qui seront pleins dans la semaine. Vous pouvez demander ce que donnerait la perte d'un rack, d'un hôte ou d'un broker.

## Données

Les topics et leur contenu : configuration, tailles, dernière écriture, topics silencieux, schémas d'un registre, messages lus avec filtres et
masquage, rejeux vers un autre topic ou cluster. Le flux dessine le chemin des producteurs aux topics, puis aux groupes : la largeur d'un
ruban est le débit, sa couleur dit ce qui ne va pas.

## Consommation

Les consumer groups : retard en messages et en temps, un niveau (Sain, À surveiller, À traiter, Sans mesure) avec sa cause et ses preuves,
membres, lecture d'un topic par un groupe, et couloir de rétention qui prévient avant qu'un groupe en retard perde des messages.

## Opérations

Ce que vous faites sur un cluster : déplacer des réplicas, rééquilibrer, élire les leaders préférés, vider un broker, réinitialiser des offsets, purger et copier un topic,
et suivre les redémarrages en continu. Chaque geste a son aperçu, sa confirmation et sa trace.

## Organisation

Les équipes qui possèdent topics, groupes et principals, un catalogue avec descriptions et étiquettes, des notes, la piste d'audit, les approbations par un second
opérateur, et les alertes avec leurs canaux. La sécurité : qui peut lire et écrire quoi, par ressource, par compte ou par équipe ; les
comptes par mot de passe et par certificat, avec le nom que donne chaque listener ; les droits d'un compte copiés vers un autre ; les quotas.

## Voyage dans le temps

La frise rejoue les 15 derniers jours. Deux dates peuvent être comparées : brokers disparus, réplicas déplacés, topics et groupes modifiés. Un lien rouvre
la vue exacte.

## Aperçu, confirmation, trace

Chaque écriture suit les mêmes trois étapes. L'aperçu dit ce qui va changer avant que rien ne soit envoyé, la confirmation est la vôtre (ou celle d'un
second opérateur si le cluster demande une approbation), et la trace va dans la piste d'audit, qui garde un an (le journal des événements garde 180 jours par défaut).

Voir aussi : [utiliser Koncierge](../4-use/README.md), [comment ça marche](how-it-works.md), [limites](limits.md).
