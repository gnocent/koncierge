# Exploitation

Le menu Exploitation répond à : qu'est-ce qui ne va pas, qu'est-ce qui s'est passé, qu'est-ce qu'on fait au cluster, et qui
l'a accepté.

| Écran | Il répond à |
|---|---|
| [Alertes](alerts.md) | Quels problèmes sont ouverts maintenant, et que faire ? |
| [Événements](events.md) | Qu'est-ce qui s'est passé sur le cluster, dans l'ordre ? |
| [Opérations](operations.md) | Quelle maintenance est déclarée ou en cours, et comment s'est-elle passée ? |
| [Rejeux](replays.md) | Quels rejeux d'une plage de topic sont en cours, en pause ou finis ? |
| [Ménage](cleanup.md) | Quels topics et groupes ne servent plus ? Lu sur l'écran, par MCP et par l'API. |
| [Approbations](approvals.md) | Quelles demandes attendent un second opérateur ? |
| [Journal](journal.md) | Qui a fait quoi sur ce cluster ? |

Rejeux et Approbations n'apparaissent que si le cluster est ouvert aux actions ; Approbations seulement s'il demande un second
opérateur ; le Journal seulement si le cluster est exploité depuis Koncierge.

Chaque écran suit la date de la barre du temps (voir le [voyage dans le temps](../time-travel.md)), sauf Alertes, Rejeux et
Approbations, qui suivent le présent, et le Journal, qui liste toutes les actions.

## Voir aussi

- [Contrôles de configuration](config-checks.md)
- [Organisation](../organization/README.md)
- [Alertes et seuils](../../3-configure/alerts-and-thresholds.md)
- [Parcours](../../5-journeys/README.md)
