# Catalogue des seuils

Cette page répond à : quelles métriques un seuil peut-il utiliser, et comment les combiner ou les comparer ?

## Catalogue des seuils

Une règle nomme `<portée>.<métrique>`. La portée dit quels objets elle juge. Chaque ligne ci-dessous est une métrique, avec son unité.

### `broker.` (the brokers, by id; need the agents of [broker-host-metrics](broker-host-metrics.md))

- `bytes_in`, `bytes_out`, `bytes_rejected` : octets/s reçus, envoyés, rejetés ; `messages_in` : messages/s.
- `produce_failed`, `fetch_failed` : requêtes en échec/s ; `produce_requests`, `fetch_requests` : toutes requêtes/s.
- `produce_failed_ratio`, `fetch_failed_ratio` : part des requêtes en échec, calculée (rien sous une requête par seconde).
- `isr_shrinks`, `isr_expands` : événements/s ; `leader_elections`, `unclean_leader_elections` : élections/s.
- `request_handler_idle`, `network_idle` : part de threads au repos, 0 saturé, 1 au repos.
- `process_cpu` : processeur pris par la JVM, sur ceux que le broker peut utiliser (son quota ou son cpuset, sinon toute la machine), rapport de 0 à 1 ; `request_queue_size` : requêtes en attente.
- `under_replicated_partitions`, `offline_partitions` : partitions.
- `active_controller` : 0 ou 1.
- `produce_p99_ms`, `fetch_consumer_p99_ms`, `fetch_follower_p99_ms` : 99e centile, ms.
- `produce_mean_ms`, `fetch_consumer_mean_ms`, `fetch_follower_mean_ms` : moyenne sur l'intervalle, ms.
- `heap_used_bytes` : octets.
- `open_fds`, `max_fds` : descripteurs de fichiers ; `fd_used_ratio` : calculé.
- `restarts_24h` : nombre de retours en 24 heures, lu dans le journal des métadonnées (pas de série : pas de `vs`).

### `host.` (the machines; `<host>:<mount point>` or `<host>:<device>` for the finer ones)

- `cpu_busy`, `memory_used_ratio` : ratios.
- `fs_used_ratio` : ratio, par point de montage.
- `net_receive_bytes`, `net_transmit_bytes` : octets/s, somme des interfaces sauf `lo` (pas de série : pas de `vs`).
- `disk_read_bytes`, `disk_written_bytes` : octets/s, par périphérique.

### `group.` (the consumer groups)

- `lag_seconds` : retard en temps.
- `lag_messages` : messages restant à lire, sur ses topics.

### `topic.` (the topics)

- `produced` : messages/s.
- `bytes` : taille sur disque, tous réplicas.
- `fill_ratio` : la plus grosse partition rapportée à `retention.bytes` (pas de série : pas de `vs`).

## Plusieurs conditions (`and`)

Ajoutez jusqu'à deux conditions à une règle ; toutes doivent tenir, pendant tout le `for`. Chacune a `metric`, `op` et `value`, sur le même genre d'objet (brokers avec brokers, un hôte avec des métriques d'hôte). Seul « et » existe. Un objet avec un trou sur une condition ne franchit pas.

```yaml
alerts:
  rules:
    - name: saturated-host
      metric: host.cpu_busy
      op: ">"
      value: 0.9
      for: 10m
      and:
        - {metric: host.memory_used_ratio, op: ">=", value: 0.85}
```

## Règles relatives (`vs`, `floor`)

`vs: 1h` ou `vs: 1d` compare à la même grandeur plus tôt. `value` est alors une variation en pourcentage (`-50` : une baisse de plus de 50 %). `floor`, dans l'unité de la métrique, écarte la règle tant que la référence est plus basse.

```yaml
alerts:
  rules:
    - {name: production-drop, metric: topic.produced, vs: 1d, op: "<", value: -50, floor: 10, for: 10m}
```

- Jugée sur des tranches de 5 minutes : une règle relative a 5 à 10 minutes de retard sur une règle absolue.
- Une référence absente, ou sous `floor`, n'est jamais un franchissement. Une tranche sans mesure n'est jamais comblée.

## « Aurait sonné N fois »

Chaque règle est rejouée sur l'historique gardé (séries de 5 minutes, 15 jours par défaut) et montrée dans la section Règles de l'écran Alertes : état actuel, épisodes et une barre par jour. C'est approximatif (pas de 5 minutes, silences et redémarrages ignorés), calculé en arrière-plan et limité aux 500 objets les plus proches du seuil. Une règle dont le `for` est sous 5 minutes est rejouée à 5. `GET /api/v1/clusters/{id}/rules` donne la même chose.

## Voir aussi

- [Alertes et seuils](alerts-and-thresholds.md)
- [Métriques des brokers et des hôtes](broker-host-metrics.md)
- [Alertes sur le journal](journal-alerts.md)
