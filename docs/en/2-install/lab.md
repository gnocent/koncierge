# Try it on real brokers (Docker lab)

This page answers: how do I see Koncierge on a real Kafka, on my machine, and cause two incidents on purpose?

The `lab/` folder of the repository starts three real Kafka 4.4 brokers (one per rack: lab-a, lab-b, lab-c), three
topics, a steady
producer and two consumer groups, `billing` and `ledger`. Nothing leaves your machine: the ports are open on 127.0.0.1
only.

## Requirements

Docker with Compose, and about 3 GB of free memory and 1 CPU core (measured: 2 GB and about a third of a core, once
started).
The first start downloads the Kafka image (about 250 MB) and then takes under a minute.

## Start

Clone the repository (the lab is its `lab/` folder), put the `koncierge` binary of your system, from the
[releases page](https://github.com/gnocent/koncierge/releases), on your path, then:

```bash
git clone https://github.com/gnocent/koncierge && cd koncierge
bash lab/scenario.sh up
koncierge serve -config lab/koncierge.yaml
```

Then open <http://127.0.0.1:8090>. You see one cluster, `Lab`: 3 brokers in 3 racks, 4 topics, 2 groups with a lag
of a few dozen messages. Koncierge only reads here (actions are closed), and `auth.mode: none` is accepted because
it listens on this machine only.

## Two incidents

| Command | In Kafka | What Koncierge shows | Back |
|---|---|---|---|
| `bash lab/scenario.sh group-stalls` | The `billing` consumer stops; the producer goes on. | Problem `stopped_with_lag` within a minute; on Groups, `billing` is stopped and its lag grows by about 1,200 per minute. | `group-recovers`: the lag falls back to a few dozen in under a minute |
| `bash lab/scenario.sh broker-down` | Broker 2 (rack lab-b) stops. | Problem `broker_lost` (severe) within 30 seconds, 2 brokers instead of 3, all 65 partitions under-replicated. | `broker-back`: under-replicated partitions back to 0 in under 30 seconds |

After a stall or a broker loss, a `growing_lag` problem may appear on both groups for a few minutes although their lag
stays below
100: the groups moved or restarted, and Koncierge looks at their trend. It clears by itself.

## What comes next

More scenarios will follow: a disk that fills, and a rebalance with its safeguards.

## Stop and erase

```bash
bash lab/scenario.sh down
```

This removes the containers and the Kafka data. Delete the `lab-data` folder too if you want Koncierge to forget the
lab.

See also: [try without Kafka](try-without-kafka.md), [add a cluster](add-a-cluster.md), [check](check.md).
