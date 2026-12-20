# Configuration checks

This page answers: which configuration has drifted from the rest of the cluster, before it causes an incident?

They are read on the Checks screen (see below), through the REST API (`GET /api/v1/clusters/{id}/checks`) and through the MCP tools `config_checks` and `morning_check` (see [MCP tools](../../reference/mcp-tools.md)). They read what the collection already holds: nothing is asked of the cluster, nothing is written, and no alert is raised.

## The screen

![The Checks screen: six tiles, and the grid of the brokers by rack with the three values that differ from the majority](../../../assets/config-checks.png)

**Operations › Checks** shows six tiles, one per check: Broker settings, Listeners, Unclean election, Single copy required, Auto-creation, Family outlier. Each says its number of findings and its level: sound, to watch, to fix, for information, or not judged. A click on a tile shows its drawing:

- the grid of the brokers by rack: one cell per broker and per setting that differs, the value of the majority said on the left, "absent" when the key is not set;
- the axis of the families: the majority and the outliers;
- the triads of copies: one copy required out of three.

On the right, **What to do?** gives for each finding the object, the setting, **Expected** and **Found**. The server does not propose a fix yet: the screen is read-only.

**Not judged** means a check has no configuration reading: it is not counted sound. The checks read the latest reading; the date chosen in the time bar does not apply to them.

In [Physical view › Gaps](../physical/gaps.md), the "Configurations that differ" section is a shortcut to Checks, as is the tile of the band. On the [home](../home.md), the Control view adds to each cluster card a **Configuration** line: the counts of the morning check by level; a click opens the checks of the cluster, and "the configuration is not read" shows when that check fails.

## The checks

Each finding names the check, its severity, the objects concerned (50 names at most, with their total), what was expected and what was found.

| Check | Rule | Severity | Example |
|---|---|---|---|
| `broker_config_differs` | A setting of a broker differs from the value most brokers hold (throttle rates and `process.roles` are left out). | warn | Broker 3 has `log.retention.hours=24` while the others have 168. |
| `listeners_differ` | The set of listener names of some brokers is not the majority's. | warn | Broker 2 lacks the listener `EXTERNAL`. |
| `unclean_election` | `unclean.leader.election.enable=true` in force on the brokers, or set on a topic. | severe | A topic sets it to true: an out-of-sync replica may become leader and lose acknowledged messages. |
| `min_isr_one` | `min.insync.replicas=1` in force on a topic replicated 3 times or more. | warn | `orders` has 3 replicas and a minimum of 1: `acks=all` protects nothing. |
| `auto_create` | `auto.create.topics.enable=true` on the brokers. | info | A typo in a client's topic name silently creates a topic. |
| `family_outlier` | In a family of 5 topics judged on a setting, a topic whose value differs from the one at least 80 % of them share. | warn or info | In the family `billing.invoices`, 9 topics keep 7 days and one keeps 1 day. |

For `min_isr_one`, a topic that inherits the cluster default is counted in one finding of scope cluster, and a topic that sets the value itself in one finding of scope topic.

## What is not judged

A configuration that was not read never produces a finding. The check goes to `skipped` with the reason, and a skipped check is unknown, not clean. The cases are:

- the configuration of the brokers or of a topic was not read (`config_unread`, or `no_broker_read` when no broker was read at all), or the replication factor could not be read (`replication_unread`);
- a topic was not described: its minimum in sync replicas is not the default, it is unknown;
- a topic is being reassigned: its replication factor is not judged, since the replicas being added are not yet part of it;
- a key absent from a broker is unknown, not `false`: only the brokers that carry the key are counted;
- the brokers are split with no majority (`no_majority`): there is no value to compare with, so none is declared abnormal.

## Families

`family_outlier` compares topics of the same family. A family is given by a rule declared in the configuration; without one, it is the first two segments of the topic name. It compares the retention, the cleanup policy, the replication factor and the minimum in sync replicas, and the retention of a compacted topic is not judged.

The severity follows the origin of the family: `warn` for a declared family, because it is a decision, and `info` for a family by default, which may only be a naming coincidence. Dead-letter and retry topics are left out, since they keep their own retention, and so are internal topics and those of Kafka Streams. When no value is held by 80 % of the family, nothing is declared abnormal and the family goes to `skipped` with `no_majority`.

## The morning check

`GET /api/v1/checks/morning` (optionally `?cluster=`) tells in one reading what is wrong: for each cluster the person may see, its state, its alerts going on, and the number of configuration findings by severity. Each count carries `config.at`, the time of the reading judged. A cluster that cannot be reached keeps its last reading, so `config.at` gives the age of its counts.

## Limits

- The checks always judge the latest reading. The history does not hold the unread configurations, so no past state is judged and the parameter `at` is refused.
- The field `remedy` of a finding is not filled yet.
- This version reads and corrects nothing: a finding says what to look at, and the change is made elsewhere.
- A page for the checks will come later.

## See also

- [Alerts](alerts.md)
- [MCP tools](../../reference/mcp-tools.md)
- [REST API](../../reference/rest-api.md)
