# Versions

Where the upgrade is, and who can be stopped now.

## What the screen shows

The verdict and the figures at the top, then two forms:

- **Drawing**: the brokers by machine and rack, each with its version, the finalized version of the cluster and the versions
  possible next. During an upgrade it shows it over time, proposes the next broker and the other copies of its partitions, and
  says what finalizing would open.
- **Table**: one broker per row, and the finalized levels of the features.

Two versions among the brokers: normal during an upgrade, worth a look when it lasts.

## What you can do

- Declare an upgrade, from the action bar.
- Click a broker: its version, since when, its stops, its partitions and leaders.
- Copy the finalization command, to run yourself on a broker.
- Export. The screen writes nothing to Kafka.

## Shortcuts

The chosen broker leads to its page, its restarts, its settings and the removal of its leaders.

## See also

- [Spread](gaps.md)
- [Racks and brokers](overview.md)
- [Configuration reference](../../reference/configuration.md)
