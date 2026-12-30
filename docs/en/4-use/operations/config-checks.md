# Configuration checks

This page answers: which configuration has drifted from the rest of the cluster, before it causes an incident?

They are read on the Checks screen (see below), through the REST API (`GET /api/v1/clusters/{id}/checks`) and through the MCP tools `config_checks` and `morning_check` (see [MCP tools](../../reference/mcp-tools.md)). They read what the collection already holds: nothing is asked of the cluster, nothing is written, and no alert is raised.

## The screen

![The Checks screen: one row per check, the brokers laid by rack, three brokers apart with the setting that sets them apart](../../../assets/config-checks.png)

**Operations › Checks** shows one row per check: on the left its name and what it spares, in the middle what was looked at, on the right what was found.

- Broker settings, Listeners, Automatic creation, Unclean election: the brokers, one column per rack. Under a broker apart, what sets it apart; a topic that allows unclean election itself is named on its own.
- A single copy required: the topics, a name or a square each; the first one at risk is brought out above, with its copies.
- Gap within a family: the families; for those apart, the topic, its value and its size.

**Tick**: checked and passed (grey on an old reading). **Cross**: stands apart, to fix or to watch; a filled square marks information. **Hatched**: not read, or no majority, so not judged, never counted sound. **Nothing to compare**: a family of under 5 topics for instance; neither good nor bad.

On the right, **What to do?** says what to start with. Choosing a broker shows the settings at stake, the expected value and the ways to its settings and to Drift; a topic, the copies it requires, its replicas, family, size, consumer groups and configuration; a family, the settings compared, their majority and the topics apart. A click on the name of a check gives its whole list. From the keyboard, Enter or Space chooses and Escape lets go. The screen is read-only and does not propose a fix yet.

Nothing is said to have passed while a check found something or could not look at everything: the verdict counts the incomplete checks. What a check leaves aside is written under what it found: topics under 3 replicas, reassignments going on, brokers with no address to compare. Beyond 200 families, the number of families listed is said.

**What to do?** never advises aligning a broker or a topic on the risky value (automatic creation, unclean election, fewer copies): it then says to fix the others. When aligning would shorten a retention or change `cleanup.policy`, it warns of what would be erased. A finding to fix or to watch comes before an old reading.

The checks read the latest reading; the date chosen in the time bar does not apply to them.

In [Physical view › Gaps](../physical/gaps.md), the "Configurations that differ" section is a shortcut to Checks, as is the tile of the band. On the [home](../home.md), a sign on the card of a cluster says that its configuration is at fault. With the cluster chosen, the column gives the counts of the morning check by level and a link to its checks; "the configuration is not read" shows when that check fails.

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
