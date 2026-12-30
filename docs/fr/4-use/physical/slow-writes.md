# Écritures lentes : est-ce Kafka ?

Un producteur (Logstash, une application, un connecteur) écrit lentement. Cette page dit comment savoir si Kafka le freine, et
quoi changer.

[![Vidéo : huit brokers attendent les copies du broker 5](../../../assets/writes-video-fr.jpg)](https://github.com/gnocent/koncierge/releases/download/v0.62.0/koncierge-ecritures-lentes-fr.mp4)

*En vidéo (1 min 43, sans son, à télécharger) : une alerte, le broker que huit autres attendent, son disque, puis les lots de Logstash.*

## Le parcours

1. **[Alertes](../operations/alerts.md)** : « broker 5 fait attendre 8 brokers ». **Vue physique**, dans la colonne de droite, mène
   à la carte. Sans alerte, commencer à l'étape 2.
2. **[Racks et brokers](overview.md)**, Voir **Écriture** : le bandeau répond. « Kafka ne freine pas » : regarder le producteur et
   ses lots (étape 5). Sinon, il nomme le broker en cause quand les mesures le désignent, et la colonne de droite dit quoi faire.
   **Dessin** relie chaque broker qui attend à celui qu'il attend ; **Temps** montre l'heure où tout a ralenti.
3. **[Santé d'un broker](zoom.md)**, choix **Écriture** : le trajet d'une écriture et la durée de chaque étape, puis trois bandes
   dans le temps (écriture, threads, lots). Ouvrir d'abord un broker qui attend, puis celui qu'il attend.
4. **[Un topic](../data/topic.md)** : tant qu'un broker freine, sa colonne de droite dit combien de ses partitions sont touchées.
5. **[Topics](../data/topics.md)** par **Lots** : les topics dont les messages partent par trop petits paquets, et le réglage à
   copier ([Petits lots](../data/small-batches.md), avec Logstash).

## Où passe le temps

Kafka chronomètre chaque écriture par étapes. La plus longue dit où regarder.

| Étape la plus longue | Ce qu'elle dit | Quoi changer |
| --- | --- | --- |
| **File d'attente** | les threads qui traitent les requêtes ne suivent pas | threads occupés et processeur libre : `num.io.threads`, doublé au plus ; processeur plein, le sien ou celui de sa machine : l'alléger ; threads libres : le processeur de sa machine, puis ses pauses (GC) |
| **Leader** | le broker écrit lentement chez lui | son disque, et les brokers de la même machine |
| **Copies** | il attend ses suiveurs (producteurs en `acks=all`) | le broker nommé ; si aucun ne se détache, `num.replica.fetchers` à 2, puis 4 ; un broker qui attend bien plus que les autres : sa carte réseau |
| **Réponse** | la réponse sort mal | threads réseau occupés : `num.network.threads`, doublé au plus ; threads libres : le processeur de sa machine, puis ses pauses (GC) |
| Aucune, mais le producteur est bridé | un quota impose une attente après la réponse | relever la limite, ou lisser l'envoi |

Koncierge donne la commande à copier ; il ne l'exécute pas.

Avec `acks=1`, le défaut de Logstash, le producteur n'attend pas les copies : un suiveur lent ne le ralentit pas, regarder plutôt
l'étape Leader. Koncierge ne conseille jamais de passer à `acks=1` : des messages se perdent si un leader tombe.

Mesuré sur trois brokers. Un voisin qui prend le processeur de la machine fait passer une écriture de moins de 1 ms à 33 ms, dont
20 à l'étape Réponse, alors que le broker ne montre que 2 % de processeur. Une carte réseau saturée se voit à l'étape Copies
(68 ms), presque pas à l'étape Réponse (0,2 ms) : Kafka tient une réponse pour envoyée dès qu'il l'a confiée au système.

## Quand une écriture est dite lente

Plus de 20 ms **et** au moins trois fois l'habitude du broker à cette heure, pendant 5 minutes. L'habitude demande 7 jours de
mesures : avant, les durées s'affichent, sans verdict ni alerte. Un broker lent depuis toujours n'alerte pas, mais l'écran
nomme quand même son étape la plus longue. Sous un lot par seconde, ou sous dix écritures par minute, rien n'est jugé, sauf si
une écriture est en cours au moins la moitié du temps : un broker presque bloqué en finit peu. Le seuil de 20 ms est celui de la
règle `slow_writes` ([alertes et seuils](../../3-configure/alerts-and-thresholds.md)).

## Ce que Koncierge ne voit pas

- Le temps passé chez le producteur (filtres, file interne) et sur le réseau jusqu'au broker : le chronomètre de Kafka démarre
  quand la requête est arrivée.
- Un producteur en particulier : les mesures sont par broker et par topic. La moyenne d'un broker mêle ses producteurs en
  `acks=all`, qui attendent les copies, et ceux en `acks=1`, qui ne les attendent pas.
- La part des commits : Kafka compte chaque commit d'un consumer group comme un lot d'un message. Sur un broker peu écrit, les
  « messages par lot » baissent d'autant. Topics par **Lots**, lu topic par topic, n'a pas ce biais.

## Ce qu'il faut

Un agent sur chaque broker ([métriques des brokers](../../3-configure/broker-host-metrics.md)) : Jolokia, ou le jmx_exporter avec
le [fichier de règles](../../../../bench/collect/jmx-exporter-kafka.yml) de cette version, qui porte les étapes. Sans agent, l'axe est grisé. Pour les lots, Jolokia suffit ; avec le
jmx_exporter, décommenter les lignes par topic du même fichier. Sans agent de machine, Koncierge ne voit pas qu'un voisin prend le processeur : il le
dit, et conseille de regarder celui-ci avant d'ajouter des threads.

## Voir aussi

- [Racks et brokers](overview.md)
- [Petits lots : régler Logstash](../data/small-batches.md)
- [Alertes](../operations/alerts.md)
