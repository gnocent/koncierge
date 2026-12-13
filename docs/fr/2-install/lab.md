# Essayer sur de vrais brokers (labo Docker)

Cette page répond à : comment voir Koncierge sur un vrai Kafka, sur mon poste, et provoquer deux incidents exprès ?

Le dossier `lab/` du dépôt démarre trois vrais brokers Kafka 4.4 (un par rack : lab-a, lab-b, lab-c), trois topics, un
producteur
à débit régulier et deux groupes de consommateurs, `billing` et `ledger`. Rien ne sort de votre machine : les ports ne
sont
ouverts que sur 127.0.0.1.

## Prérequis

Docker avec Compose, et environ 3 Go de mémoire libre et 1 cœur (mesuré : 2 Go et environ un tiers de cœur, une fois
démarré).
Le premier démarrage télécharge l'image Kafka (environ 250 Mo), puis dure moins d'une minute.

## Démarrer

Clonez le dépôt (le labo est son dossier `lab/`), mettez dans votre chemin le binaire `koncierge` de votre
système, pris sur la [page des releases](https://github.com/gnocent/koncierge/releases), puis :

```bash
git clone https://github.com/gnocent/koncierge && cd koncierge
bash lab/scenario.sh up
koncierge serve -config lab/koncierge.yaml
```

Ouvrez ensuite <http://127.0.0.1:8090>. Vous voyez un cluster, `Lab` : 3 brokers sur 3 racks, 4 topics, 2 groupes
avec un retard de quelques dizaines de messages. Koncierge ne fait ici que lire (les actions sont fermées), et
`auth.mode: none` est accepté parce qu'il n'écoute que sur cette machine.

## Deux incidents

| Commande | Dans Kafka | Ce que Koncierge montre | Retour |
|---|---|---|---|
| `bash lab/scenario.sh group-stalls` | Le consommateur `billing` s'arrête ; le producteur continue. | Problème `stopped_with_lag` en une minute ; sur Groupes, `billing` est arrêté et son retard grandit d'environ 1 200 par minute. | `group-recovers` : le retard retombe à quelques dizaines en moins d'une minute |
| `bash lab/scenario.sh broker-down` | Le broker 2 (rack lab-b) s'arrête. | Problème `broker_lost` (sévère) en 30 secondes, 2 brokers au lieu de 3, les 65 partitions sous-répliquées. | `broker-back` : partitions sous-répliquées revenues à 0 en moins de 30 secondes |

Après un arrêt de groupe ou une perte de broker, un problème `growing_lag` peut apparaître sur les deux groupes
pendant quelques
minutes alors que leur retard reste sous 100 : les groupes ont bougé ou redémarré, et Koncierge regarde leur tendance.
Il disparaît seul.

## La suite

D'autres scénarios arriveront : un disque qui se remplit, et un rééquilibrage avec ses garde-fous.

## Arrêter et effacer

```bash
bash lab/scenario.sh down
```

Cela supprime les conteneurs et les données de Kafka. Supprimez aussi le dossier `lab-data` pour que Koncierge oublie
le labo.

Voir aussi : [l'essayer sans Kafka](try-without-kafka.md), [ajouter un cluster](add-a-cluster.md), [check](check.md).
