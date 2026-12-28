# Racks and brokers

The first screen of the Physical view: where the work is, who stands out, and what would be lost if something stopped.

## What the screen shows

At the top, the verdict, then the topics, the consumer groups, what is produced and read per second, and the disk used.

**View** chooses what the map brings forward: **Rate**, **Disk**, **Leaders**, **Load**, **Replication**, **Requests** or
**Exchanges**. Three forms:

- **Drawing**: a column per rack, a box per machine, a card per broker, with its traffic over the period, its disk, its leaders
  and replicas, its CPU and the mark of the controller. A broker at twice its neighbours or more is framed. Under each rack:
  whether it can stop without losing anything. **Exchanges** draws the topics, the leaders by rack, the consumer groups and the
  copy from one rack to another.
- **Time**: a curve per broker, produced above and read below, on one scale.
- **Table**: a row per broker.

Beyond 14 brokers, a field filters the map.

## What you can do

- Click a broker: the column on the right says what happens **If it stops**, and leads to its replicas, its health and the
  consumer groups exposed.
- **Simulate a loss**: the loss of a rack, a machine or a broker shows on the map, with the leaders to elect again and the
  partitions touched. Nothing is sent to Kafka. **Leave the simulation** returns to the map.
- **Rebalance** or **Elect leaders** from the action bar ([reassignments.md](reassignments.md)).

## Shortcuts

A rack, a machine or a broker opens its page ([zoom.md](zoom.md)); the figures at the top marked ↗ lead to their screen.

## See also

- [Rack, machine and broker](zoom.md)
- [Reassignments](reassignments.md)
- [Alerts](../operations/alerts.md)
