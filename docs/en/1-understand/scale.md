# Scale

This page answers: how big a cluster does Koncierge follow, and on what evidence?

Koncierge is built for up to 100,000 partitions. Views stay readable at that size because they group topics into families and
zoom down to one partition.

## What was measured

Simulator without a network, 36 brokers in 3 racks, 25,000 topics, 112,015 partitions, 15 days of history:

| | Mean | Worst |
|---|---|---|
| Topology capture | 264 ms | 2.6 s |
| Offsets cycle | 408 ms | 1.7 s |
| A screen, with the full history | | 2.1 s |

A real Kafka of 12 brokers (1 CPU each, on a single machine) was raised up to 100,080 partitions, 25,007 topics and 2,004 groups. The brokers were saturated. Once the climb was over, the capture took 3.1 s in median there (56 s at worst) and the offsets cycle 4.8 s (33 s at worst). During the climb, both stayed under 15 s in median up to about 80,000 partitions. From 50,000 partitions, a rebalance or drain plan was refused there ([limits](limits.md)).

## Collection pace

Left out, the intervals follow the size of the cluster:

| Size | Configurations | Log dirs |
|---|---|---|
| Up to 1,250 topics, 25,000 partitions | 30 s | 30 s |
| 10,000 partitions, 2,500 topics | 1 min | 30 s |
| 100,000 partitions, 25,000 topics | 10 min | 2 min |

## Cold start

At 100,000 partitions the first reading came 54 s after the start (measured).

## What is not proven

The figures come from the simulator, a fake broker speaking the real protocol, and a bench. No production cluster was followed:
see [limits](limits.md). To size the machine, see [footprint](footprint.md).

See also: [collection and history](collection.md), [footprint](footprint.md), [limits](limits.md), [configuration](../reference/configuration.md).
