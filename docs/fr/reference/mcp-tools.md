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
| État | `list_clusters`, `next_actions`, `cluster_status`, `list_brokers`, `broker_detail`, `broker_metrics`, `broker_inside`, `broker_impact`, `what_if_lost`, `restart_ready`, `versions`, `koncierge_health` |
| Topics et groupes | `list_topics`, `topic_detail`, `topics_growth`, `topics_partitioning`, `list_groups`, `group_detail`, `cleanup_candidates`, `lag_grid`, `consumer_topology`, `families`, `group_families`, `search` |
| Flux et historique | `flow`, `activity`, `history` (un broker, un rack ou une machine ; les octets produits dans un topic), `compare` (2 à 4 séries d'une même unité sur une courbe), `events`, `chronicle`, `moves`, `leadership_away` |
| Diagnostic | `diagnose_group`, `diagnose_topic`, `remedies`, `config_checks`, `morning_check` |
| Alertes | `alerts`, `alert_channels`, `rules`, `rule_trial` (ce qu'une règle non enregistrée aurait fait), `approvals`, `audit` |
| Droits et organisation | `access`, `acls`, `quotas`, `accounts`, `teams`, `notes`, `annotations`, `operations`, `koncierge_rights` |
| Écosystème | `schemas`, `compatibility`, `connectors`, `connect_health`, `connector_history`, `connect_plugins`, `streams_apps`, `streams_app`, `replays` |
| Messages et courrier | `message_reading` (un coût et un lien, jamais le contenu), `message_prepare`, `message_drafts`, `message_sends` |
| Cluster à ajouter (super administrateurs seulement) | `check_cluster`, `add_cluster` |
| Guidage | `guide` (fiches embarquées et notes de l'organisation), `open_screen` |
| Plans (opérateurs seulement) | `plan_move`, `plan_rebalance`, `plan_leaders`, `plan_demote`, `plan_demote_back`, `plan_retry`, `plan_cancel_outside`, `plan_unthrottle`, `plan_offsets_reset`, `plan_offsets_restore`, `plan_group_skip`, `plan_group_deletion`, `plan_group_remove_member`, `plan_topic_config`, `plan_topic_purge`, `plan_topic_partitions`, `plan_topic_copy`, `plan_acl`, `plan_annotation`, `plan_operation` |

Les outils d'état disent le niveau de ce qu'ils renvoient, parmi `ok`, `warn`, `bad` ou `mute` (Sain, À surveiller, À traiter, Sans mesure), avec sa cause : `list_clusters`, `broker_detail`, `topic_detail`, `group_detail`, les lignes de `list_topics` et de `list_brokers`, et les racks de `list_brokers group_by=rack` pour leur objet ; les lignes de `list_groups` comme leur `health`.

`check_cluster` et `add_cluster` font ce que fait l'assistant « Ajouter un cluster » de l'interface, avec ses contrôles et ses codes ; un appelant qui n'est pas super administrateur n'écrit rien et reçoit seulement le `link` du récapitulatif. Ils ne prennent jamais de mot de passe : un contrôle qui en demanderait répond `current_password_required`, et un ajout qui en a besoin, ou qui affaiblit quelque chose à confirmer, n'écrit rien et rend l'id, les affaiblissements et un `link` vers le récapitulatif prérempli où la personne le saisit.

`config_checks` liste les configurations jugées anormales sur un cluster, d'après le dernier relevé (voir [contrôles de configuration](../4-use/operations/config-checks.md)). Il liste 30 constats au plus, les plus graves d'abord, et `findings_total` dit combien il y en a ; `skipped` est borné de la même façon, avec `skipped_total`. `morning_check` donne, pour chaque cluster que la personne peut voir, son état, ses alertes en cours et le nombre de constats de configuration par gravité ; ses listes sont bornées, et `issues_total`, `alerts_total` et `clusters_total` comptent ce qui n'est pas listé.

`group_detail` donne aussi `where_is_the_lag` : une phrase, puis la valeur de tête des premiers axes (membre, machine, rack client, sous-réseau, broker, rack du broker, topic) avec sa part du retard et de la charge, et les axes qui n'ont qu'une valeur (`common_axes`). C'est la même radiographie que la Carte de la fiche du groupe. Il dit aussi, pour un groupe du protocole consumer ou share (Kafka 4.x), son `epoch`, le `member_epoch` de chaque membre et, pour le protocole consumer, sa `target` (l'affectation que le groupe a décidée pour lui, `{}` quand il doit tout rendre). Les membres en retard sur l'époque du groupe passent en premier, et `behind_epoch` les compte. Pour le protocole consumer, `lagging` donne les membres qui restent derrière l'époque ou tiennent encore ce qui n'est plus dans leur cible, par identifiant de membre avec la date depuis laquelle ils sont vus ainsi (en direct seulement, et chacun de ces membres dit son `id`). Chaque membre en retard donne aussi `to_give_up`, les partitions qu'il doit encore rendre par topic (`{}` pour aucune), déduites de la dernière affectation vue quand il était à jour, moins sa cible ; absent si Koncierge a démarré pendant le rééquilibrage. Un groupe classic n'a aucun de ces champs.

## Les outils du tableau

Ils lisent ou écrivent le tableau personnel de la personne du jeton, jamais un cluster. Chaque écriture s'annule.

| Outil | Ce qu'il fait |
|---|---|
| `dashboard_read` | Lit les blocs du tableau (ce que chacun montre, sous quelle forme), leur disposition, et les formes avec leurs tailles. |
| `dashboard_set_block` | Ajoute ou modifie un bloc ; une case (`col`, `row`) facultative, sinon la première place libre ; un bloc modifié garde sa case. 22 formes (dont `quadrant`, `ranking`, `beforeafter`, `waterfall`, `deviation`, `balance` et `horizon`, avec `measure_y` obligatoire et `measure_size` facultatif pour le quadrant), dont `multiples` (avec `scale` : `shared` ou `own`), `treemap`, `topology`, `thread` (un topic ou un groupe, un seul nom), `events` (objet `cluster`, sans sélection), `saturation` (objet `broker`, `rack`, `host` ou `group`, fenêtre `now`), `partitions` (un topic, un seul nom, fenêtre `now` sans mesure, ou une fenêtre avec une mesure), `matrix` (objet `group`, sélection `top`, `names` ou `pattern`, fenêtre `now`) et `calendar` (un objet, une mesure qui garde un historique, fenêtre `7d` ou `15d`) ; `calendar` prend une mesure ; `saturation` en prend une facultative (vide : le disque, ou la rétention pour un groupe ; sinon `broker_fd_used_ratio` ou `host_memory_used_ratio`) ; `partitions` et `matrix` aussi : `partitions` vide à `now`, sinon `topic_rate`, `topic_size` ou `topic_readers` sur une fenêtre ; `matrix` vide (retard en messages) ou `group_topic_delay` (retard en temps, un topic par série, les 10 pires, sur une courbe, une carte de chaleur ou des mini-courbes d'un groupe). Les mesures sont listées par famille dans la description de l'outil, la machine (`host`) est un objet comme les autres, et une mesure qui vient d'un agent est refusée sur un cluster qui n'a pas cet agent. `usual: true` sur une `line` dessine la plage habituelle de l'heure derrière la courbe (fenêtre `24h` ou `7d`, une seule série, une mesure marquée comme l'admettant, jamais avec `reduce` `sum` ou `max`). Avec `dry_run: true`, rien n'est enregistré : la réponse donne `verdicts` (pour chaque forme, si elle convient, les réductions qui l'admettent et le code du refus), `count` (les objets que la sélection trouve), `placed`, `shortened`, `refuse` (`blocks` ou `rows` quand aucune place ne peut être faite) ou `error` quand le bloc lui-même est refusé. La sélection `all` prend tous les brokers, tous les racks ou toutes les machines du cluster (et seulement pour `multiples`, `topology`, `saturation` et `balance`). Tous les outils `dashboard_*` prennent `board` : `global` ou l'id d'un cluster pour le tableau de la page de ce cluster ; absent, c'est le tableau global (dans le panneau de l'assistant : le tableau que la personne regarde) ; le cluster dont parle un bloc va dans `block.clusters`. Sans case, un bloc neuf qui ne tient pas fait de la place : les autres sont raccourcis, jamais sous le minimum de leur forme, et le bloc prend une taille plus petite de sa propre forme s'il le faut. La réponse donne `placed` (`col`, `row`, `w`, `h`) et, quand le bloc neuf en a raccourci d'autres, `shortened`. |
| `dashboard_move` | Déplace un bloc vers une case (`col`, `row`) ; les blocs recouverts s'écartent, le tableau reste tassé vers le haut. |
| `dashboard_resize` | Redimensionne un bloc ; une taille hors des bornes de sa forme y est ramenée. |
| `dashboard_remove` | Retire un bloc. |
| `dashboard_undo` | Annule le dernier lot de changements : tous ceux d'un message à l'assistant, d'une requête MCP, ou un geste fait dans la page. Un accès plateforme n'a que `dashboard_read`. |

Un outil de plan renvoie le même aperçu que l'API et le lien vers le formulaire rempli : la personne vérifie et confirme dans Koncierge, où une
approbation s'applique si le cluster en demande une. Les plans sont gardés une heure en mémoire. Les noms et les notes écrits par des tiers sont lus comme des données,
jamais comme des instructions. Les contenus de messages et les secrets n'atteignent jamais l'assistant.

Voir aussi : [assistant](../4-use/assistant.md), [API REST](rest-api.md), [sécurité et approbations](../3-configure/security-and-approvals.md).
