# Échelle

Cette page répond à : quelle taille de cluster Koncierge suit-il, et sur quelles preuves ?

Koncierge est conçu pour aller jusqu'à 100 000 partitions. Les vues restent lisibles à cette taille parce qu'elles groupent les topics en familles et
descendent jusqu'à une partition.

## Ce qui a été mesuré

Simulateur sans réseau, 36 brokers sur 3 racks, 25 000 topics, 112 015 partitions, 15 jours d'historique :

| | Moyenne | Pire cas |
|---|---|---|
| Capture de la topologie | 264 ms | 2,6 s |
| Cycle des offsets | 408 ms | 1,7 s |
| Un écran, avec tout l'historique | | 2,1 s |

Un vrai Kafka de 12 brokers (1 CPU chacun, sur une seule machine) a été monté jusqu'à 100 080 partitions, 25 007 topics et 2 004 groupes. Les brokers étaient saturés. Une fois la montée finie, la capture y a pris 3,1 s en médiane (56 s au pire) et le cycle des offsets 4,8 s (33 s au pire). Pendant la montée, les deux sont restés sous 15 s en médiane jusqu'à environ 80 000 partitions. À partir de 50 000 partitions, un plan de rééquilibrage ou de vidage y était refusé ([limites](limits.md)).

## Rythme de collecte

Laissés tels quels, les intervalles suivent la taille du cluster :

| Taille | Configurations | Log dirs |
|---|---|---|
| Jusqu'à 1 250 topics, 25 000 partitions | 30 s | 30 s |
| 10 000 partitions, 2 500 topics | 1 min | 30 s |
| 100 000 partitions, 25 000 topics | 10 min | 2 min |

## Démarrage à froid

À 100 000 partitions, la première lecture est arrivée 54 s après le démarrage (mesuré).

## Ce qui n'est pas prouvé

Les chiffres viennent du simulateur, d'un faux broker qui parle le vrai protocole et d'un banc. Aucun cluster de production n'a été suivi :
voir les [limites](limits.md). Pour dimensionner la machine, voir l'[empreinte](footprint.md).

Voir aussi : [collecte et historique](collection.md), [empreinte](footprint.md), [limites](limits.md), [configuration](../reference/configuration.md).
