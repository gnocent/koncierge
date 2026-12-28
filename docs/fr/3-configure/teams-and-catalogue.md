# Équipes et catalogue

Cette page répond à : comment dire qui possède un topic ou un groupe, et décrire les topics ?

## Équipes

Les équipes se déclarent sous `teams:` dans les réglages (appliquées à chaud). Chaque motif est une expression régulière cherchée n'importe où dans le nom ; ancrez-la (`^orders-` pour un préfixe, `^orders$` pour un nom). Un principal est comparé tel que Kafka l'écrit (`User:alice`).

```yaml
teams:
  - name: payments
    topics: ["^payments\\.", "^billing$"]
    groups: ["^payments-"]
    principals: ["^User:payments-"]
    webhook: {url: https://chat.example/hooks/payments}
    mail: {to: [payments-oncall@example]}
```

- La première équipe qui correspond possède l'objet ; ce qu'aucune équipe ne revendique est sans équipe.
- L'équipe est montrée sur les topics, les groupes et les principals de l'écran Sécurité, filtre leurs listes (`?team=`), et l'onglet Équipes de l'organisation les rassemble. Sur cet onglet, un super administrateur peut **donner une équipe** à un topic ou un consumer group : la règle proposée est ajoutée à la configuration.
- Une alerte qui touche un topic ou un groupe d'une équipe va aussi à son webhook et à son courrier, en plus des canaux globaux. Le courrier utilise le relais de `alerts.mail`.
- Les équipes ne donnent aucun droit : elles disent qui possède, rien de plus.
- `koncierge check` avertit d'un motif qui correspond aussi au-delà du début d'un nom (`orders` attrape `preorders`).

## Filtres des listes

Les listes filtrent côté serveur avant que la page soit découpée : le total, les pages et l'export sont donc ceux de la liste filtrée. Une valeur fausse donne un 400.

- Topics : `health` (`ok`, `under_replicated`, `under_min_isr`, `offline`), `min_bytes`, `min_lag`, `min_partitions`, `q`, `family`, `team`, `tag`, `internal`.
- Groupes : `state`, `health` (`ok`, `warn`, `bad`), `min_lag`, `q`, `family`, `team`, `topic`.
- Familles : `health`, `min_lag`, `min_bytes`, `q`.
- Sécurité : `team` sur les ACL, les comptes et les quotas (`-` pour sans équipe), `mechanism` et `no_acl=1` sur les comptes.

L'assistant peut ouvrir une liste filtrée avec les mêmes filtres ; le serveur les vérifie et écrit l'adresse.

## Catalogue

Le catalogue, c'est ce que les gens disent d'un topic : une description (2 000 caractères au plus) et des étiquettes (20 au plus ; minuscules, lettres, chiffres, points, tirets, tirets bas). Il est gardé par cluster et par nom de topic dans Koncierge, pas dans Kafka, tel qu'il est maintenant, sans historique.

- Les lecteurs le lisent ; les opérateurs du cluster le modifient. Chaque modification est auditée (`catalog.update`).
- Les listes de topics filtrent par étiquette.
- Si un topic disparaît, sa fiche reste, marquée orpheline, jusqu'à ce que quelqu'un la vide.

## Voir aussi

- [Alertes et seuils](alerts-and-thresholds.md)
- [Sécurité et approbations](security-and-approvals.md)
- [Écrans de l'organisation](../4-use/organization/README.md)
