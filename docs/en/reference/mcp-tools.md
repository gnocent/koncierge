# MCP tools

This page answers: what can an assistant do through Koncierge's MCP server?

The MCP server is optional and off by default (`assistant.mcp: true`). The same catalogue of tools serves the chat panel and `/mcp`. Tools act with the
rights of the person who calls: a cluster where the person has no role does not exist for it. **They prepare, the person decides**: no tool
acts on a cluster. The `dashboard_*` tools write only the personal dashboard of the person, and each write can be undone. Every call goes to the audit trail (`assistant.tool`).

## The server

`/mcp` speaks JSON-RPC 2.0 over Streamable HTTP (versions 2025-06-18 and 2025-03-26), tools only, no session. It asks for a personal
token, created in the account menu ("MCP tokens"), shown once, sent as `Authorization: Bearer`. The token carries the role of the person
and lasts 90 days; an account holds 20 tokens at most. For one agent shared by an organization, a super administrator creates a platform access (directory mode only): read-only,
at most reader, naming the person on each request in the `X-Koncierge-On-Behalf-Of` header.

## The tools

| For | Tools |
|---|---|
| State | `list_clusters`, `next_actions`, `cluster_status`, `list_brokers`, `broker_detail`, `broker_metrics`, `broker_inside`, `broker_impact`, `what_if_lost`, `restart_ready`, `versions`, `koncierge_health` |
| Topics and groups | `list_topics`, `topic_detail`, `topics_growth`, `topics_partitioning`, `list_groups`, `group_detail`, `cleanup_candidates`, `lag_grid`, `consumer_topology`, `families`, `group_families`, `search` |
| Flow and history | `flow`, `activity`, `history` (a broker, a rack or a machine; the bytes produced into a topic), `compare` (2 to 4 series of one unit on one curve), `events`, `chronicle`, `moves`, `leadership_away` |
| Diagnosis | `diagnose_group`, `diagnose_topic`, `remedies`, `config_checks`, `morning_check` |
| Alerts | `alerts`, `alert_channels`, `rules`, `rule_trial` (what an unsaved rule would have done), `approvals`, `audit` |
| Rights and organization | `access`, `acls`, `quotas`, `accounts`, `teams`, `notes`, `annotations`, `operations`, `koncierge_rights` |
| Ecosystem | `schemas`, `compatibility`, `connectors`, `connect_health`, `connector_history`, `connect_plugins`, `streams_apps`, `streams_app`, `replays` |
| Messages and mail | `message_reading` (a cost and a link, never the content), `message_prepare`, `message_drafts`, `message_sends` |
| Cluster to add (super administrators only) | `check_cluster`, `add_cluster` |
| Guidance | `guide` (embedded sheets and the organization's notes), `open_screen` |
| Plans (operators only) | `plan_move`, `plan_rebalance`, `plan_leaders`, `plan_demote`, `plan_demote_back`, `plan_retry`, `plan_cancel_outside`, `plan_unthrottle`, `plan_offsets_reset`, `plan_offsets_restore`, `plan_group_skip`, `plan_group_deletion`, `plan_group_remove_member`, `plan_topic_config`, `plan_topic_purge`, `plan_topic_partitions`, `plan_topic_copy`, `plan_acl`, `plan_annotation`, `plan_operation` |

The state tools say the level of what they return, one of `ok`, `warn`, `bad` or `mute` (Healthy, To watch, To handle, No measure), with its cause: `list_clusters`, `broker_detail`, `topic_detail`, `group_detail`, the rows of `list_topics` and `list_brokers`, and the racks of `list_brokers group_by=rack` for their object; the rows of `list_groups` as their health.

`check_cluster` and `add_cluster` do what the assistant "Add a cluster" of the interface does, with its checks and its codes; a caller who is not a super administrator writes nothing and only gets the `link` to the summary. They never take a password: a check that would need it answers `current_password_required`, and an add that needs it, or that weakens something to confirm, writes nothing and gives the id, the weakenings and a `link` to the filled-in summary where the person types it.

`config_checks` lists the configurations found abnormal on a cluster, from the last reading (see [configuration checks](../4-use/operations/config-checks.md)). It lists 30 findings at most, the most severe first, and `findings_total` says how many there are; `skipped` is bounded the same way, with `skipped_total`. `morning_check` gives, for each cluster the person may see, its state, its alerts going on and the number of configuration findings by severity; its lists are bounded, and `issues_total`, `alerts_total` and `clusters_total` count what is not listed.

`group_detail` also gives `where_is_the_lag`: a sentence, then the leading value of the first axes (member, machine, client rack, sub-network, broker, broker rack, topic) with its share of the lag and of the load, and the axes that have a single value (`common_axes`). It is the same X-ray as the Map of the group page. It also says, for a group of the consumer or share protocol (Kafka 4.x), its `epoch`, the `member_epoch` of each member and, for the consumer protocol, its `target` (the assignment the group decided for it, `{}` when it must give everything up). The members behind the epoch of the group come first, and `behind_epoch` counts them. For the consumer protocol, `lagging` gives the members that stay behind the epoch or hold what is no longer in their target, by member id with the date they were first seen so (live only, and each of these members says its `id`). Each member behind also gives `to_give_up`, the partitions it must still give up by topic (`{}` for none), deduced from the last assignment seen while it was up to date, less its target; absent when Koncierge started during the move. A classic group has none of these fields.

## The dashboard tools

They read or write the personal dashboard of the person of the token, never a cluster. Each write can be undone.

| Tool | What it does |
|---|---|
| `dashboard_read` | Reads the blocks of the dashboard (what each shows, under which form), their layout, and the forms with their sizes. |
| `dashboard_set_block` | Adds or changes a block; an optional cell (`col`, `row`), otherwise the first free place; a changed block keeps its cell. 22 forms (among them `quadrant`, `ranking`, `beforeafter`, `waterfall`, `deviation`, `balance` and `horizon`, with `measure_y` required and `measure_size` optional for the quadrant), among them `multiples` (with `scale`: `shared` or `own`), `treemap`, `topology`, `thread` (one topic or one group, a single name), `events` (object `cluster`, no selection), `saturation` (object `broker`, `rack`, `host` or `group`, window `now`), `partitions` (one topic, a single name, window `now` without a measure, or a window with a measure), `matrix` (object `group`, selection `top`, `names` or `pattern`, window `now`) and `calendar` (one object, a measure that keeps a history, window `7d` or `15d`); `calendar` takes a measure; `saturation` takes an optional one (left out: the disk, or the retention for a group; else `broker_fd_used_ratio` or `host_memory_used_ratio`); so do `partitions` (left out at `now`, else `topic_rate`, `topic_size` or `topic_readers` over a window) and `matrix` (left out: the lag in messages, or `group_topic_delay`, the lag in time, one topic per series, the 10 worst, on a line, a heatmap or small multiples of a group). The measures are listed by family in the description of the tool, the machine (`host`) is an object like the others, and a measure that comes from an agent is refused on a cluster without that agent. `usual: true` on a `line` draws the usual range of the hour behind the curve (window `24h` or `7d`, one series, a measure marked as taking it, never with `reduce` `sum` or `max`). With `dry_run: true` nothing is saved: the answer gives `verdicts` (for each form, whether it suits, the reductions that admit it and the code of the refusal), `count` (the objects the selection finds), `placed`, `shortened`, `refuse` (`blocks` or `rows` when no place can be made) or `error` when the block itself is refused. The selection `all` takes every broker, every rack or every machine of the cluster (and only for `multiples`, `topology`, `saturation` and `balance`). Every `dashboard_*` tool takes `board`: `global` or the id of a cluster for the dashboard of that cluster's page; left out, it is the global one (in the assistant panel: the dashboard the person looks at); the cluster a block is about goes in `block.clusters`. Without a cell, a new block that does not fit makes room: the others are shortened, never below the minimum of their form, and the block takes a smaller size of its own form if it must. The answer gives `placed` (`col`, `row`, `w`, `h`) and, when the new block shortened others, `shortened`. |
| `dashboard_move` | Moves a block to a cell (`col`, `row`); the blocks it covers move aside, the dashboard stays packed upwards. |
| `dashboard_resize` | Resizes a block; a size out of the bounds of its form is brought back within them. |
| `dashboard_remove` | Removes a block. |
| `dashboard_undo` | Undoes the last set of changes: all those of one message to the assistant, of one MCP request, or one gesture made in the page. A platform access has `dashboard_read` only. |

A plan tool returns the same preview as the API and the link to the filled form: the person checks and confirms in Koncierge, where an
approval applies if the cluster asks for one. Plans are kept one hour in memory. Names and notes written by third parties are read as data,
never as instructions. Message contents and secrets never reach the assistant.

See also: [assistant](../4-use/assistant.md), [REST API](rest-api.md), [security and approvals](../3-configure/security-and-approvals.md).
