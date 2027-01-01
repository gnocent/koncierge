# Alertes sur les événements du journal

Cette page répond à : comment être notifié une seule fois quand un fait survient, comme un topic supprimé ou une ACL modifiée ?

Un seuil dit qu'une grandeur dure. Certains faits n'ont ni début ni fin. `alerts.events` déclare des règles qui notifient une fois un événement du journal, avec les mêmes types que la frise.

```yaml
alerts:
  events:
    - name: topics-prod-deleted
      types: [topic_deleted]
      match: "^prod\\."
      severity: severe
    - name: rights-changes
      types: [acl_added, acl_removed, topic_config_changed, broker_config_changed]
      severity: warn
```

- `name` est partagé avec `alerts.rules` ; un doublon est refusé.
- `types` : au moins un type du journal.
- `match` : expression régulière cherchée dans l'objet de l'événement (topic, groupe, broker, principal). Sans elle, tous les objets.
- `clusters` limite la règle ; `severity` vaut `info`, `warn` (défaut) ou `severe`.
- Une erreur de configuration empêche le démarrage ; `koncierge check` dit quelle règle.

## Comment elle notifie

- Une notification, phase `event` : pas d'alerte suivie, pas de fin, pas de `alerts.min_duration`, pas de commentaire du modèle, et `alerts.exclude` ne s'applique pas.
- Elle va aux canaux globaux et aux équipes qui possèdent un topic ou un groupe des événements.
- Une rafale est une seule notification : une fenêtre de 60 s s'ouvre au premier événement, et un message part à la fin avec le nombre et les trois premiers objets (400 topics créés d'un coup : un seul message). Comptez 60 à 70 s de délai.
- Un silence sur le cluster ou sur l'objet, jugé à la date de l'événement, la retire pour de bon.
- Le texte suit `assistant.language`, donne les heures en UTC, et dit « hors Koncierge » ou « par Koncierge » quand l'origine est connue (les ACL suivies la connaissent). Dans le courrier, `teams` et `mattermost`, les types d'événement portent le nom de l'écran.

## Ni rattrapage, ni doublon

Chaque cluster a un curseur dans le journal, gardé en base. Au premier démarrage, il est posé sur le dernier événement : une nouvelle règle ne réveille rien du passé. Les événements tombés pendant un arrêt de Koncierge sont notifiés au redémarrage, et jamais deux fois.

## Où on le voit

- Le journal marque chaque événement notifié (`notified` : la règle, le canal, l'équipe) ; un lot notifié en partie dit « 3 sur 400 ».
- La section Règles de l'écran Alertes montre la règle avec « aurait sonné N fois » sur le journal gardé.
- L'export porte un événement `alert.event` (voir [observability-export](observability-export.md)).

## Limites

La notification n'est pas instantanée. Un changement fait pendant que Koncierge est arrêté n'a pas d'événement pour les ACL. Les règles se déclarent dans l'onglet YAML de la section `alerts` seulement.

## Voir aussi

- [Alertes et seuils](alerts-and-thresholds.md)
- [Sécurité et approbations](security-and-approvals.md)
- [Référence : API REST](../reference/rest-api.md)
