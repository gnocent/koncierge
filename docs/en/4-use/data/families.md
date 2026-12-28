# Families

How the topics of a cluster are grouped by name, and which ones weigh.

## What it shows

A **family** is a set of topics sharing the start of their name. A verdict and five figures (space used, what comes in, what goes
out, families behind, families without a team), then **Families by** **Size**, **Rate**, **Reading** or **Lag**, in three forms:

- **Drawing**: one box per family. The area is always the space on disk (at a past date, partitions, since bytes are only known
  live). The 24 h curve is that of the chosen measure; the bar, the topics of the family, in red those that are late; on the
  right, one ribbon per consumer group.
- **Time**: one line per family, the curves of the Topics screen, over the period of the foot of the page. Under the pointer, the
  bytes per second follow the messages per second.
- **Table**: one row per family, sortable.

**Size** also says how many families are growing.

## What you can do

- Choose a family: the right column gives its figures and consumer groups, and offers to give it a team.
- Create a topic from the title.
- Filter by name, topic or team, and by state with the chips at the foot (read late, without a reader, healthy).

## Shortcuts

A family leads to its topics and flows.

## See also

- [Topics](topics.md)
- [Flow](../consumption/flow.md)
- [Teams](../organization/teams.md)
