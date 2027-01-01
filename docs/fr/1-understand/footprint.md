# Empreinte

Cette page répond à : que demande Koncierge à Kafka, et à la machine qui l'exécute ?

## Sur Kafka

La collecte ne fait que lire, presque tout par l'Admin API. À 100 000 partitions, 25 000 topics et 12 brokers, un cycle d'offsets coûte deux requêtes
par broker, environ 8,6 Mio lus et 5,6 Mio écrits par cycle (comptés sur un faux broker) : moins de 1 Mo/s à un cycle toutes les 15 s. Une capture
de topologie ajoute une requête de métadonnées, une requête de log dirs par broker et une requête de configuration par lot de 1 000 topics.

La collecte protège le cluster :
- un cycle ne prend jamais plus d'un quart du temps, et un throttle de Kafka est respecté ;
- deux cycles ne se chevauchent jamais ;
- un broker qui reste muet pendant une étape (15 s) est mis de côté jusqu'au cycle suivant, et ses derniers chiffres restent à l'écran avec la date de lecture ;
- les requêtes vers les contrôleurs ont leur propre délai court et leur propre connexion.

Les lectures facultatives (flux des commits des groupes, journal des contrôleurs, ACL, share groups, features) ajoutent chacune un nombre borné de requêtes de lecture. Derrière un consumer group qui semble bloqué, Koncierge lit aussi des messages : environ 6 Mio par partition, vingt partitions et 5 s par cycle au plus ([sécurité et confiance](security-and-trust.md)).
`koncierge_kafka_requests_total` et ses voisines dans `/metrics` donnent le compte réel sur votre cluster, et
`koncierge check` indique ce que coûte un cycle ([contrôle](../2-install/check.md)).

## Sur la machine

- **Mémoire** : environ 0,7 à 0,9 Gio résidents à 100 000 partitions sur le simulateur, jusqu’à 1,1 Gio face à un vrai Kafka de 12 brokers. Prévoyez 1 à 2 Gio, plus si l'historique est long.
- **Disque** : l'historique suit une dent de scie hebdomadaire, avec 15 à 22 jours gardés pour une rétention de 15 jours. À pleine taille, le point haut est
  d'environ 13 à 15 Gio (extrapolé de cinq jours de mesures, pas mesuré au-delà). Laissez de la place pour la réécriture d'une semaine et pour une sauvegarde. Les bases rendent leurs pages libres au disque (`auto_vacuum` incrémental). Une base déjà existante est convertie une seule fois, au premier démarrage de la 0.45, et seulement si le disque a deux fois sa taille de libre ; le journal dit le début de la conversion et sa durée, ou pourquoi elle attend le démarrage suivant.
- **CPU** : le flux des commits des groupes a pris 0,13 cœur à 100 000 partitions (2 004 groupes).

## Ce que reçoit le disque

Les séries sont classées par temps pour qu'un flush touche des pages voisines : environ 12 fois moins d'écritures qu'une disposition naïve (mesuré au quarantième de la taille complète).

Voir aussi : [échelle](scale.md), [prérequis](../2-install/requirements.md), [disque plein](../2-install/full-disk.md).
