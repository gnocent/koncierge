# Consumption

The menu that shows who reads what, and how well.

Use it when the question is "who": which consumer group is behind, which application reads this topic, which connector moves this
data.

| Screen | It answers | Page |
|---|---|---|
| Flow | From producers to consumer groups, how much, and what goes wrong on the way? | [flow.md](flow.md) |
| Consumer groups | Which consumer groups are behind, and what do they share? | [groups.md](groups.md) |
| A consumer group | What happened to it, where is its lag, who are its members? | [group.md](group.md) |
| Streams | Which Kafka Streams application asks for action, and why? | [streams.md](streams.md) |
| Connect | Which connectors are not running, and why? | [connect.md](connect.md) |

Connect shows only when the cluster declares a Kafka Connect cluster.

## How to read the drawings

- **Flow**: the width of a ribbon is a rate, its colour the lag. What produces is on the left, what reads on the right.
- **Lag of a consumer group**: split along seven axes (host, member, client rack, broker, broker rack, subnet, topic); it opens on
  the first one that explains the lag.
- **Colour of the lag**: from green (up to date) to red (2 h behind or more).
- **Time**: dated drawings follow the period of the frieze, at the foot of the screen.

## See also

- [Data](../data/README.md)
- [Time travel](../time-travel.md)
- [Journeys by situation](../../5-journeys/README.md)
