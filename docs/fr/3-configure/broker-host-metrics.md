# Métriques des brokers et des hôtes

Cette page répond à : comment lire les métriques internes des brokers et des machines ?

Un cluster peut dire où écoutent des agents de métriques : le **jmx_exporter** (format Prometheus) ou **Jolokia** (JSON sur HTTP) dans la JVM de chaque broker, et le **node_exporter** sur chaque machine. Koncierge les lit chaque minute (10 s par appel, 16 agents à la fois, dans une boucle à part qui ne ralentit jamais la capture Kafka), transforme les compteurs en débits et garde une valeur par minute pendant `retention.coarse` (3 jours) et la moyenne sur 5 minutes pendant `retention.aggregates` (15 jours). Sans ces sections, rien n'est lu.

```yaml
clusters:
  - id: prod
    metrics:
      source: prometheus        # ou jolokia
      port: 7071                # sur l'hôte que le broker annonce
      # scheme: https
      # username: koncierge
      # password_file: agent.pw
      # tls: {ca_file: ca.pem}
      # brokers: {3: "kafka-c.example:7072"}
    hosts:
      port: 9100
      # names: {kafka-a: "10.0.0.1:9100"}
```

- L'adresse de l'agent d'un broker est son hôte annoncé plus `port`, sauf si `brokers` en donne une autre. `metrics.port` est obligatoire même si `brokers` nomme chaque broker.
- Les machines suivent la table broker vers hôte (`hosts.map`, `hosts.pattern`, sinon le nom annoncé). Vu de l'extérieur de Docker, chaque broker annonce `localhost` : renseignez `hosts.map`.
- Les secrets sont lus dans des fichiers seulement. Une page de plus de 16 Mio est refusée.
- Jolokia 1.7 et 2.x sont lus. Les débits viennent des compteurs, jamais de `OneMinuteRate`.
- Jolokia sait aussi modifier un broker : sans fichier d'accès, qui atteint son port le peut. N'autorisez que la lecture, depuis la seule machine de Koncierge ; [l'assistant d'ajout](../2-install/add-a-cluster.md) donne ce fichier et la ligne de démarrage.

## Les 34 métriques de l'agent

Mêmes noms quel que soit l'agent : débits d'octets et de messages, requêtes en échec et totales, changements d'ISR, élections de leader, part de repos des threads de requêtes et réseau, taille de file, partitions sous-répliquées et hors ligne, contrôleur actif, latences p99 et moyennes, CPU (part des processeurs que le broker peut utiliser : ceux de son conteneur, quota ou cpuset, sinon ceux de toute la machine) et tas de la JVM, descripteurs de fichiers, et, pour une écriture, la durée de chacune de ses étapes. Koncierge en calcule 5 autres (3 ratios, redémarrages, écriture lente) : 39 par broker au catalogue. La liste avec les unités est dans le [catalogue des seuils](thresholds-catalogue.md). Certaines sont facultatives : avec le jmx_exporter, elles demandent le fichier de règles de Koncierge et sont dites « absentes » sans lui. Pour une machine : CPU, mémoire, chaque système de fichiers, disque et interface réseau (Docker, tmpfs, loop et interfaces virtuelles sont écartés).

## Les étapes d'une écriture

Kafka chronomètre chaque écriture : file d'attente, leader, copies, file des réponses, envoi, et l'attente imposée par un quota.
Elles alimentent l'axe **Écriture** ([Écritures lentes](../4-use/physical/slow-writes.md)). Avec le jmx_exporter, **mettre à jour
le [fichier de règles](../../../bench/collect/jmx-exporter-kafka.yml)** de Koncierge pour les avoir : avec un ancien fichier, la durée totale d'une écriture s'affiche sans ses étapes (l'axe n'est grisé que sans agent).

## La lecture par topic

Les lots par topic viennent d'une seconde requête de Jolokia, pour 50 topics au plus par broker et par lecture. Avec le
jmx_exporter, **décommenter les lignes par topic** du [fichier de règles](../../../bench/collect/jmx-exporter-kafka.yml) de Koncierge :
trois en haut, une règle à la fin. Elles ajoutent trois séries pour chaque topic dont le broker est leader. L'exemple d'origine du
jmx_exporter a déjà ces séries, mais pas la durée d'une écriture : avec lui seul, **Écriture** reste « non mesurée » et
`slow_writes` ne peut pas sonner.

## Où on les voit

La page d'un broker a une section *Métriques internes* : état de l'agent, puis des courbes (produit et lu, p99 du produce et du fetch, temps de repos, file, CPU, tas). Le zoom sur une machine montre CPU, mémoire, systèmes de fichiers, disques et réseau. Un agent muet dit depuis quand et pourquoi.

## Ce qui ne va pas

- `agent_silent`, `host_agent_silent` (avertissement).
- `request_threads_saturated` : threads au repos sous 20 % sur 5 minutes (avertissement, sévère sous 10 %).
- `network_threads_saturated` : threads réseau au repos sous 20 % sur 5 minutes (avertissement, sévère sous 10 %).
- `host_disk_full` : un système de fichiers à plus de 85 % (avertissement, sévère au-delà de 95 %). Le système de fichiers d'un répertoire de logs dont le broker dit la taille est laissé au problème du broker (`disk_full`, `disk_saturation`) : un disque compte une fois. Il reste un problème de la machine si le broker ne dit pas sa taille, et pour tout autre système de fichiers (`/`, `/var`).

Ils passent par les [alertes](alerts-and-thresholds.md). Vous pouvez aussi écrire des [seuils](thresholds-catalogue.md) sur chacune de ces métriques.

## Vérifier

`koncierge check` essaie chaque agent : combien répondent, lesquels non et pourquoi, et, dans une ligne `partial:`, les métriques absentes.

## Export et assistant

Les valeurs sortent avec les autres niveaux, sous `export.max_series` (voir [observability-export](observability-export.md)). L'outil `broker_metrics` de l'assistant donne la dernière valeur, la moyenne sur 15 minutes et la tendance ; aucun identifiant ne lui parvient.

## Limites

Un broker arrêté sort de la liste des agents : aucun `agent_silent` n'est levé pour lui. Le disque est dit en octets par l'historique et l'export, et en pourcentage du répertoire le plus plein par les alertes : deux sources, deux chiffres.

## Voir aussi

- [Catalogue des seuils](thresholds-catalogue.md)
- [Export vers l'observabilité](observability-export.md)
- [Ajouter un cluster](../2-install/add-a-cluster.md)
