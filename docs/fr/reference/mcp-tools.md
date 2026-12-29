# Outils MCP

Cette page répond à : que peut faire un assistant par le serveur MCP de Koncierge ?

Le serveur MCP est facultatif et désactivé par défaut (`assistant.mcp: true`). Le même catalogue d'outils sert le panneau de discussion et `/mcp`. Les outils agissent avec les
droits de la personne qui appelle : un cluster où la personne n'a aucun rôle n'existe pas pour elle. **Ils préparent, la personne décide** : aucun outil
n'agit sur un cluster. Les outils `dashboard_*` n'écrivent que le tableau personnel de la personne, et chaque écriture s'annule. Chaque appel va dans la piste d'audit (`assistant.tool`).

## Le serveur

`/mcp` parle JSON-RPC 2.0 sur HTTP en flux (versions 2025-06-18 et 2025-03-26), outils seulement, sans session. Il demande un jeton
personnel, créé dans le menu du compte (« Jetons MCP »), montré une seule fois, envoyé en `Authorization: Bearer`. Le jeton porte le rôle de la personne
et dure 90 jours ; un compte en détient 20 au plus. Pour un agent partagé par une organisation, un super administrateur crée un accès plateforme (mode annuaire seulement) : en lecture seule,
au plus lecteur, nommant la personne à chaque requête dans l'en-tête `X-Koncierge-On-Behalf-Of`.

## Les outils

| Pour | Outils |
|---|---|
| État | `list_clusters`, `next_actions`, `cluster_status`, `list_brokers`, `broker_detail`, `broker_metrics`, `broker_inside`, `through`, `broker_configuration`, `broker_replicas`, `broker_impact`, `brokers_writes`, `what_if_lost`, `rack_exchanges`, `restart_ready`, `versions`, `koncierge_health` |
| Topics et groupes | `list_topics`, `topic_detail`, `topics_growth`, `topics_partitioning`, `topics_batching`, `list_groups`, `groups_board`, `group_detail`, `cleanup_candidates`, `lag_grid`, `consumer_topology`, `families`, `group_families`, `search` |
| Flux et historique | `flow`, `activity`, `history` (un broker, un rack ou une machine ; les octets produits dans un topic), `compare` (2 à 4 séries d'une même unité sur une courbe), `events`, `chronicle`, `changes_between`, `moves`, `leadership_away` |
| Diagnostic | `diagnose_group`, `diagnose_topic`, `remedies`, `config_checks`, `morning_check` |
| Alertes | `alerts`, `alert_channels`, `rules` (avec `limits`, les seuils des réglages sur tous les clusters), `rule_trial` (ce qu'une règle non enregistrée aurait fait ; sur une mesure d'agent, rejouée à la minute sur 72 h), `approvals`, `audit` |
| Droits et organisation | `access`, `acls`, `quotas`, `accounts`, `teams` (avec `everywhere`, ce que chaque équipe possède sur tous les clusters), `notes`, `annotations`, `operations`, `koncierge_rights` |
| Écosystème | `schemas`, `compatibility`, `connectors`, `connect_health`, `connector_history`, `connect_plugins`, `streams_apps`, `streams_app`, `replays` |
| Messages et courrier | `message_reading` (un coût et un lien, jamais le contenu), `message_prepare`, `message_drafts`, `message_sends` (les courriers partis, et l'état de chaque canal de notification ; ni texte ni adresse) |
| Cluster à ajouter (super administrateurs seulement) | `check_cluster`, `add_cluster` |
| Guidage | `guide` (fiches embarquées et notes de l'organisation), `explain_screen` (comment lire un écran, zone par zone ; sans zone pour un écran pas encore expliqué), `open_screen` (avec `steps`, il montre ces zones l'une après l'autre) |
| Plans (opérateurs seulement) | `plan_move`, `plan_rebalance`, `plan_leaders`, `plan_demote`, `plan_demote_back`, `plan_retry`, `plan_cancel_outside`, `plan_unthrottle`, `plan_offsets_reset`, `plan_offsets_restore`, `plan_group_skip`, `plan_group_deletion`, `plan_group_remove_member`, `plan_topic_config`, `plan_topic_purge`, `plan_topic_partitions`, `plan_topic_copy`, `plan_acl`, `plan_annotation`, `plan_operation` |

Ce que rend chaque outil, champ par champ, est dans [ce que chaque outil rend](mcp-answers.md).

## Les outils du tableau

Ils lisent ou écrivent le tableau personnel de la personne du jeton, jamais un cluster. Chaque écriture s'annule.

| Outil | Ce qu'il fait |
|---|---|
| `dashboard_read` | Lit les blocs du tableau (ce que chacun montre, sous quelle forme), leur disposition, et les formes avec leurs tailles. |
| `dashboard_set_block` | Ajoute ou modifie un bloc ; une case (`col`, `row`) facultative, sinon la première place libre ; un bloc modifié garde sa case. 28 formes (dont `quadrant`, `ranking`, `beforeafter`, `waterfall`, `deviation`, `balance`, `horizon` et `peaks`, avec `measure_y` obligatoire et `measure_size` facultatif pour le quadrant), dont `multiples` (avec `scale` : `shared` ou `own`), `treemap`, `topology`, `thread` (un topic ou un groupe, un seul nom), `events` (objet `cluster`, sans sélection), `saturation` (objet `broker`, `rack`, `host` ou `group`, fenêtre `now`), `partitions` (un topic, un seul nom, fenêtre `now` sans mesure, ou une fenêtre avec une mesure), `matrix` (objet `group`, sélection `top`, `names` ou `pattern`, fenêtre `now`), `calendar` (un objet, une mesure qui garde un historique, fenêtre `7d` ou `15d`), `candles` et `ridges` (comme `calendar`, fenêtre `24h` à `15d` pour `candles`), `cumulative` (un groupe, un seul nom, fenêtre `6h` à `15d`, sans mesure), `parallel` (3 à 30 topics, groupes, brokers ou machines, fenêtre `now` : `measure` pour le premier axe, `measures` pour les 2 à 5 suivants, toutes différentes) et `marimekko` (2 à 12 topics, `topic_size`, fenêtre `now`) ; `calendar` prend une mesure ; `saturation` en prend une facultative (vide : le disque, ou la rétention pour un groupe ; sinon `broker_fd_used_ratio` ou `host_memory_used_ratio`) ; `partitions` et `matrix` aussi : `partitions` vide à `now`, sinon `topic_rate`, `topic_size` ou `topic_readers` sur une fenêtre ; `matrix` vide (retard en messages) ou `group_topic_delay` (retard en temps, un topic par série, les 10 pires, sur une courbe, une carte de chaleur ou des mini-courbes d'un groupe). Les mesures sont listées par famille dans la description de l'outil, la machine (`host`) est un objet comme les autres, et une mesure qui vient d'un agent est refusée sur un cluster qui n'a pas cet agent. `usual: true` sur une `line` dessine la plage habituelle de l'heure derrière la courbe (fenêtre `24h` ou `7d`, une seule série, une mesure marquée comme l'admettant, jamais avec `reduce` `sum` ou `max`). Avec `dry_run: true`, rien n'est enregistré : la réponse donne `verdicts` (pour chaque forme, si elle convient, les réductions qui l'admettent et le code du refus), `count` (les objets que la sélection trouve), `placed`, `shortened`, `refuse` (`blocks` ou `rows` quand aucune place ne peut être faite) ou `error` quand le bloc lui-même est refusé. La sélection `all` prend tous les brokers, tous les racks ou toutes les machines du cluster (et seulement pour `multiples`, `topology`, `saturation` et `balance`). Tous les outils `dashboard_*` prennent `board` : `global` ou l'id d'un cluster pour le tableau de la page de ce cluster ; absent, c'est le tableau global (dans le panneau de l'assistant : le tableau que la personne regarde) ; le cluster dont parle un bloc va dans `block.clusters`. Sans case, un bloc neuf qui ne tient pas fait de la place : les autres sont raccourcis, jamais sous le minimum de leur forme, et le bloc prend une taille plus petite de sa propre forme s'il le faut. La réponse donne `placed` (`col`, `row`, `w`, `h`) et, quand le bloc neuf en a raccourci d'autres, `shortened`. |
| `dashboard_move` | Déplace un bloc vers une case (`col`, `row`) ; les blocs recouverts s'écartent, le tableau reste tassé vers le haut. |
| `dashboard_resize` | Redimensionne un bloc ; une taille hors des bornes de sa forme y est ramenée. |
| `dashboard_remove` | Retire un bloc. |
| `dashboard_undo` | Annule le dernier lot de changements : tous ceux d'un message à l'assistant, d'une requête MCP, ou un geste fait dans la page. Un accès plateforme n'a que `dashboard_read`. |

Un outil de plan renvoie le même aperçu que l'API et le lien vers le formulaire rempli : la personne vérifie et confirme dans Koncierge, où une
approbation s'applique si le cluster en demande une. Les plans sont gardés une heure en mémoire. Les noms et les notes écrits par des tiers sont lus comme des données,
jamais comme des instructions. Les contenus de messages et les secrets n'atteignent jamais l'assistant.

Voir aussi : [assistant](../4-use/assistant.md), [API REST](rest-api.md), [sécurité et approbations](../3-configure/security-and-approvals.md).
