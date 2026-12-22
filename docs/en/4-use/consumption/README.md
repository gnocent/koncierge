# Consumption

The menu that shows who reads what, and how well.

Use it when the question is "who": which consumer group is behind, which application reads this topic, which connector moves
this data.

| Screen | It answers | Page |
|---|---|---|
| Flow | From the producers to the groups, how much, and what is wrong along the way? | [flow.md](flow.md) |
| Consumer groups | Which groups are healthy, to watch, to handle? | [groups.md](groups.md) |
| A consumer group | Where is it, why is it behind, who are its members? | [group.md](group.md) |
| Streams | Which Kafka Streams applications run, and what is their topology? | [streams.md](streams.md) |
| Connect | Which connectors run, and which fail? | [connect.md](connect.md) |

Connect appears only when the cluster declares a Kafka Connect cluster.

## How the drawings read

- **Flow** (sankey): the width of a band is a rate, the colour says what is wrong. Produced on the left, read on the right.
- **Blocks and maps**: area follows the measure, colour the level (healthy, to watch, to handle, no measure).
- **Map of a group**: the lag of a group along seven axes (member, machine, rack, sub-network, broker, topic), with the most telling one first.
- **Curves**: always over the period of the time bar.

## See also

- [Data](../data/README.md)
- [Time travel](../time-travel.md)
- [A consumer group falls behind](../../5-journeys/README.md)
