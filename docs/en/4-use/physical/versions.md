# Versions

Which version each broker runs, and what the cluster has switched on.

## What it shows

A band counts the brokers on the main version, those still on an older one, since when versions are mixed, and the next to
climb. Then three views, as toggles:

- **Map of the brokers**: the cluster drawn rack by rack, each broker with its version.
- **History by machine**: the versions over time, machine by machine, so that an upgrade reads as a sequence.
- **Table**: one broker per row.

A block **Version and features** lists the finalized features of the cluster as **Levels** (or a table). On a Kafka 4.x cluster
the page also names the ELR of degraded partitions (which broker is awaited for them to resume without loss), a broker
isolated by the controller, and a dedicated controller that went down, with what that does to the quorum.

Two different versions among the brokers raise a "mixed versions" problem: normal during an upgrade, a point to look at when it
lasts.

## What you can do

Export the versions of the brokers. Nothing here writes to Kafka.

## Shortcuts

A broker opens its page; a machine opens its zoom.

## See also

- [Gaps](gaps.md)
- [Racks and brokers](overview.md)
- [Configuration reference](../../reference/configuration.md)
