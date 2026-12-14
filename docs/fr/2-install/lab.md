# Essayer sur de vrais brokers (labo Docker)

Cette page répond à : comment voir Koncierge sur un vrai Kafka, sur mon poste, et provoquer quatre incidents exprès ?

Le dossier `lab/` du dépôt démarre trois vrais brokers Kafka 4.4 (un par rack : lab-a, lab-b, lab-c), trois topics, un
producteur
à débit régulier et deux groupes de consommateurs, `billing` et `ledger`. Rien ne sort de votre machine : les ports ne
sont
ouverts que sur 127.0.0.1.

## Prérequis

Docker avec Compose, et environ 3,5 Go de mémoire libre et 1 cœur (chaque broker est limité à 832 Mo, dont un disque
de 192 Mo en mémoire pour ses logs ; mesuré une fois démarré : environ 1 Go pour les trois brokers et un tiers de cœur).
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
avec un retard de quelques dizaines de messages. Les actions sont ouvertes dans `lab/koncierge.yaml`, parce que le labo est un cluster jetable : Koncierge peut y
déplacer des réplicas. `auth.mode: none` est accepté parce qu'il n'écoute que sur cette machine.

### Tout en Docker

Sans le binaire, une commande construit Koncierge depuis le dépôt et le lance dans un conteneur à côté des brokers :

```bash
bash lab/scenario.sh up-all
```

Le premier lancement construit l'image (quelques minutes : il télécharge l'image Go et les modules), les suivants durent
environ une minute. Ouvrez ensuite <http://127.0.0.1:8090> : le même cluster, les mêmes quatre incidents. La commande
refuse de démarrer si le port 8090 est déjà pris, par exemple par un `koncierge serve` lancé à la main. Le conteneur
lit `lab/koncierge-docker.yaml`, est limité à 256 Mo et ne publie son port que sur 127.0.0.1 ; il écoute sur `0.0.0.0`
dans son propre réseau, d'où `auth.allow_unauthenticated_network: true` dans ce fichier : un réglage pour ce labo
seulement, à ne pas recopier sur un serveur que d'autres peuvent joindre.

## Quatre incidents

| Commande | Dans Kafka | Ce que Koncierge montre | Retour |
|---|---|---|---|
| `bash lab/scenario.sh group-stalls` | Le consommateur `billing` s'arrête ; le producteur continue. | Problème `stopped_with_lag` en une minute ; sur Groupes, `billing` est arrêté et son retard grandit d'environ 1 200 par minute. | `group-recovers` : le retard retombe à quelques dizaines en moins d'une minute |
| `bash lab/scenario.sh broker-down` | Le broker 2 (rack lab-b) s'arrête. | Problème `broker_lost` (sévère) en 30 secondes, 2 brokers au lieu de 3, les 65 partitions sous-répliquées. | `broker-back` : partitions sous-répliquées revenues à 0 en moins de 30 secondes |
| `bash lab/scenario.sh disk-fills` | Un topic `lab-fill`, à un réplica sur le broker 3, remplit son disque de 192 Mo à environ 90 %. | Problème `disk_full` sur le broker 3 en une minute (le seuil est à 85 %) ; la jauge de disque du broker le dit. | `disk-frees` : le topic est supprimé, le problème tombe en 90 secondes environ (Kafka libère les fichiers après un délai) |
| `bash lab/scenario.sh unbalance` | Un topic `lab-uneven` : 48 partitions, 2 réplicas, tous sur les brokers 1 et 2. | Le broker 3 porte 65 réplicas quand les deux autres en portent 113, et le topic n'a aucun réplica dans le rack lab-c. Suivez [un rééquilibrage de réplicas](../5-journeys/rebalance.md) : l'aperçu liste les partitions à déplacer ; une fois lancé, le rééquilibrage se clôt en quelques secondes et le topic est sur les 3 brokers. | `unbalance-reset` : le topic est supprimé |

## Arrêter et effacer

```bash
bash lab/scenario.sh down
```

Cela supprime les conteneurs et les données de Kafka, ainsi que le conteneur de Koncierge et ses données si vous
l'avez lancé par `up-all`. Supprimez aussi le dossier `lab-data` pour qu'un Koncierge lancé depuis le binaire oublie le labo.

Voir aussi : [l'essayer sans Kafka](try-without-kafka.md), [ajouter un cluster](add-a-cluster.md), [check](check.md).
