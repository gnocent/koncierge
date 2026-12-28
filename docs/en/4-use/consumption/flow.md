# Flow

The path of the data, from producers to consumer groups through topics.

## What it shows

Is what is produced read, and where does it wait? A verdict and the figures, then the producers, the topics, the consumer
groups and the lag of each over the period. The thickness of a ribbon is its rate, its colour the lag; a stopped consumer
group is hatched, a topic without a reader ends dotted.

**Flow** **End to end** (the axis it opens on) follows the whole chain: producers, topics, brokers in their rack, consumers,
consumer groups and their lag. A click lights the path of an object; the table gives one line a topic and consumer group.
Kafka does not name producers: the screen counts them, and names only the source connectors that Connect declares.

**Flow by** **Family**, **Topic** or **Broker**, as a **Drawing** or a **Table**. On a large cluster, what has no room is
gathered into "N others". At a past date, producers are not counted.

## What you can do

- Choose a line: the right column gives its figures and leads to its other screens.
- **Show only this one** or **Open this family** zooms; the breadcrumb goes back up one level.
- Filter freely: "broker 3", a rack, a machine, a consumer, a connector or two words together; only the paths that answer stay. The address keeps the choice.
- A second click on what is chosen keeps only that, in a token that the cross or Escape removes.
- **Compare with** marks what changed and lists what disappeared.

## Shortcuts

The right column opens the topics and consumer groups of the chosen line.

## See also

- [Consumer groups](groups.md)
- [Topics](../data/topics.md)
- [Racks and brokers](../physical/overview.md)
