# Try it on real brokers (Docker lab)

This page answers: how do I see Koncierge on a real Kafka, on my machine, and cause four incidents on purpose?

The `lab/` folder of the repository starts three real Kafka 4.4 brokers (one per rack: lab-a, lab-b, lab-c), three
topics, a steady
producer and two consumer groups, `billing` and `ledger`. Nothing leaves your machine: the ports are open on 127.0.0.1
only.

## Requirements

Docker with Compose, and about 3.5 GB of free memory and 1 CPU core (each broker is limited to 832 MB, of which a
192 MB disk in memory for its logs; measured once started: about 1 GB for the three brokers and a third of a core).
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
of a few dozen messages. Actions are open in `lab/koncierge.yaml`, because the lab is a throwaway cluster: Koncierge can move replicas here.
`auth.mode: none` is accepted because it listens on this machine only.

### Everything in Docker

Without the binary, one command builds Koncierge from the repository and runs it in a container next to the brokers:

```bash
bash lab/scenario.sh up-all
```

The first run builds the image (a few minutes: it downloads the Go image and the modules), the next ones take about a
minute. Then open <http://127.0.0.1:8090>: the same cluster, the same four incidents. The command refuses to start
when the port 8090 is already taken, for instance by a `koncierge serve` you started by hand. The container reads
`lab/koncierge-docker.yaml`, is limited to 256 MB and publishes its port on 127.0.0.1 only; it listens on `0.0.0.0`
inside its own network, which is why that file sets `auth.allow_unauthenticated_network: true`: a setting for this
lab only, not to be copied to a server that others can reach.

## Four incidents

| Command | In Kafka | What Koncierge shows | Back |
|---|---|---|---|
| `bash lab/scenario.sh group-stalls` | The `billing` consumer stops; the producer goes on. | Problem `stopped_with_lag` within a minute; on Groups, `billing` is stopped and its lag grows by about 1,200 per minute. | `group-recovers`: the lag falls back to a few dozen in under a minute |
| `bash lab/scenario.sh broker-down` | Broker 2 (rack lab-b) stops. | Problem `broker_lost` (severe) within 30 seconds, 2 brokers instead of 3, all 65 partitions under-replicated. | `broker-back`: under-replicated partitions back to 0 in under 30 seconds |
| `bash lab/scenario.sh disk-fills` | A topic `lab-fill`, with one replica on broker 3, fills its 192 MB disk to about 90%. | Problem `disk_full` on broker 3 within a minute (the threshold is 85%); the disk gauge of the broker says it. | `disk-frees`: the topic is deleted, the problem falls in about 90 seconds (Kafka frees the files after a delay) |
| `bash lab/scenario.sh unbalance` | A topic `lab-uneven`: 48 partitions, 2 replicas, all on brokers 1 and 2. | Broker 3 holds 65 replicas when the two others hold 113, and the topic has no replica in rack lab-c. Follow [a rebalance of replicas](../5-journeys/rebalance.md): the preview lists the partitions to move; once launched, the rebalance closes in a few seconds and the topic lies on the 3 brokers. | `unbalance-reset`: the topic is deleted |

## Stop and erase

```bash
bash lab/scenario.sh down
```

This removes the containers and the Kafka data, and the Koncierge container with its data when you started it with
`up-all`. Delete the `lab-data` folder too if you want a Koncierge run from the binary to forget the lab.

See also: [try without Kafka](try-without-kafka.md), [add a cluster](add-a-cluster.md), [check](check.md).
