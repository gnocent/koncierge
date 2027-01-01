# Footprint

This page answers: what does Koncierge ask of Kafka, and of the machine that runs it?

## On Kafka

The collection only reads, nearly all of it through the Admin API. At 100,000 partitions, 25,000 topics and 12 brokers, one offsets cycle costs two requests
per broker, about 8.6 MiB read and 5.6 MiB written per cycle (counted on a fake broker): under 1 MB/s at one cycle every 15 s. A topology
capture adds one metadata request, one log dirs request per broker and one configuration request per batch of 1,000 topics.

The collection protects the cluster:
- a cycle never takes more than a quarter of the time, and a throttle from Kafka is followed;
- two cycles never overlap;
- a broker that stays silent for a step (15 s) is set aside until the next cycle, and its last figures stay on screen with the date they were read;
- the requests to the controllers have their own short delay and connection.

Optional readings (the groups' commit stream, controllers' log, ACLs, share groups, features) each add a bounded number of read requests. Behind a consumer group that seems blocked, Koncierge also fetches messages: about 6 MiB a partition, twenty partitions and 5 s a cycle at most ([security and trust](security-and-trust.md)).
`koncierge_kafka_requests_total` and its neighbours in `/metrics` give the real count on your cluster, and
`koncierge check` reports what one cycle costs ([check](../2-install/check.md)).

## On the machine

- **Memory**: about 0.7 to 0.9 GiB resident at 100,000 partitions on the simulator, up to 1.1 GiB against a real Kafka of 12 brokers. Plan 1 to 2 GiB, more if the history is long.
- **Disk**: the history follows a weekly sawtooth, with 15 to 22 days kept for a retention of 15 days. At full size the highest point is
  about 13 to 15 GiB (extrapolated from five days of measures, not measured beyond). Leave room for a rewrite of a week and for a backup. The databases give their free pages back to the disk (incremental `auto_vacuum`). A database that exists already is converted once, at the first start of 0.45, and only if the disk has twice its size free; the log says when the conversion begins and how long it took, or why it waits for the next start.
- **CPU**: the groups' commit stream took 0.13 core at 100,000 partitions (2,004 groups).

## What the disk receives

Series are classed by time so that a flush touches neighbouring pages: about 12 times fewer writes than a naive layout (measured at one fortieth of the full size).

See also: [scale](scale.md), [requirements](../2-install/requirements.md), [full disk](../2-install/full-disk.md).
