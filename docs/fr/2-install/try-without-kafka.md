# L'essayer sans Kafka

Cette page répond à : comment voir Koncierge fonctionner sans aucun cluster ?

Un cluster simulé ne demande rien d'autre. Go 1.27 suffit, car l'interface est déjà construite dans le dépôt :

```bash
make build
```

Enregistrez ceci sous `koncierge.yaml` :

```yaml
auth:
  mode: none
clusters:
  - id: demo
    name: Demo
    sim: demo
    sim_replay: 15m
    sim_speed: 30
```

```bash
bin/koncierge serve -config koncierge.yaml
```

Ouvrez <http://127.0.0.1:8090>. Ce cluster rejoue 15 minutes en 30 secondes : un hôte est perdu, puis revient.

Avec `auth.mode: none`, tout le monde est opérateur : Koncierge refuse donc d'écouter en dehors de la machine
([premier démarrage](first-run.md)).

## Autres préréglages simulés

Remplacez `sim: demo` par un autre préréglage :

- `small` : un petit cluster, celui de la configuration d'exemple.
- `large` : 25 000 topics et 100 000 partitions.
- `showcase2`, `showcase3`, `showcase5` : 2, 3 et 5 racks, avec douze heures d'incidents quand `sim_replay: 12h`.
- `wide` : 2 000 topics lus par un seul groupe. `dense` : 96 brokers sur 3 racks.
- `kafka4` : un cluster Kafka 4.x avec les quatre types de groupes, les features, l'ELR et des certificats.
- `certificates` : des comptes que Kafka nomme par leur certificat, dont un qu'aucun listener ne donne ([sécurité](../4-use/organization/accounts-by-certificate.md)).
- `streams` : trois applications Kafka Streams, une en retard, une arrêtée.
- `retention` : des topics et des groupes faits pour montrer le couloir de rétention.
- `agents` : des agents de métriques dont tous ne vont pas bien.

Les scripts du dossier `recette/` lancent des démos toutes prêtes sur des données simulées (ni Kafka ni Docker).

Voir aussi : [premier démarrage](first-run.md), [ce que ça fait](../1-understand/what-it-does.md), [ajouter un cluster](add-a-cluster.md).
