# Exploitation

Le menu Exploitation répond à : qu'est-ce qui ne va pas, qu'est-ce qui s'est passé, qu'est-ce qu'on fait au cluster, et qui
l'a accepté.

| Écran | Il répond à |
|---|---|
| [Alertes](alerts.md) | Qu'est-ce qui sonne, et qui s'en occupe ? |
| [Événements](events.md) | Que s'est-il passé sur le cluster ? |
| [Opérations](operations.md) | Quelle maintenance est en cours, et quelles interventions ont eu lieu ? |
| [Rejeux](replays.md) | Où en est la copie d'un topic vers un autre ? |
| [Ménage](cleanup.md) | Qu'est-ce qui ne sert plus, et qu'est-ce qui le retient ? |
| [Approbations](approvals.md) | Quelles demandes attendent un second opérateur ? |
| [Contrôles](config-checks.md) | Quelle configuration s'écarte du reste du cluster ? |
| [Journal](journal.md) | Qu'a-t-on fait sur ce cluster ? |

Rejeux n'apparaît que si le cluster est ouvert aux actions ; Approbations seulement si tu opères un cluster qui demande un
second opérateur ; le Journal seulement si tu l'opères.

Événements, Opérations et Journal suivent la date de la barre du temps (voir le [voyage dans le temps](../time-travel.md)).
Alertes, Rejeux, Ménage, Approbations et Contrôles se lisent au présent.

## Voir aussi

- [Organisation](../organization/README.md)
- [Alertes et seuils](../../3-configure/alerts-and-thresholds.md)
- [Parcours](../../5-journeys/README.md)
