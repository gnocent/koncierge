# Small batches: setting Logstash

Kafka writes, copies and confirms batch by batch. Messages sent one by one therefore cost it ten times more writes than the same
ones in batches of ten. **[Topics](topics.md)** by **Batches** shows the topics concerned and gives the block to copy: the
end of the [slow writes video](../physical/slow-writes.md) shows it.

## When a topic is to be regrouped

A full batch holds at least 10 messages, without waiting more than one second. A topic whose batches are less than half
full can gain. These topics are judged together: as long as full batches would spare over 5 % of the batches of the cluster, the
biggest gain is flagged, and the topics like it with it. Many small topics therefore count as much as a big one. Koncierge reads
the 50 topics written to the most.

## The settings

- **Messages over 1.6 KiB**: `batch_size` is 16 KiB by default. At 10 KiB a message, a batch holds only one. Raise it to between
  128 and 512 KiB. It helps even when each partition receives little: without a key, Logstash fills one partition at a time.
- **A key (`message_key`) or the `partitioner` `round_robin`**: messages scatter over the partitions, and batches stay small.
  Keep a key only if the order by key matters.
- **A key, or several topics in one Logstash**: its packet (`pipeline.batch.size`, 125 messages) is shared between the partitions,
  or between the topics, and each receives only a few. This starts at four topics with messages of 10 KiB, at two with 3 KiB.
  Raise it to 500 at least, and set `linger_ms` to 20 with it: what a worker sends at once then leaves in the same batches.
- **`linger_ms` never goes alone.** A worker waits for all the answers to its packet before it takes the next one, and `linger_ms`
  makes each of these waits longer. With the default packet, a worker that runs flat out loses half of its throughput. At 5 ms, it
  gathers fewer messages; beyond 20, it adds almost nothing.
- **At a low rate, a big packet makes messages wait.** A worker keeps its messages until its packet is full, as long as one comes
  at least every 50 ms (`pipeline.batch.delay`). The screen says how long, for one and for four workers (`pipeline.workers`): the
  wait is multiplied by their number. Under 20 messages a second per worker, the packet leaves almost empty, and these two settings
  change almost nothing.
- **`buffer_memory`** is in the block when the batches of all the partitions exceed its default 32 MiB.
- **`compression_type => "lz4"`** reduces what has to be written and copied. `zstd` reduces more and costs more CPU: to be tried
  if the network is the limit, which Koncierge does not measure.

## What it changes

Measured with Logstash 8.19, three brokers whose logs are in memory, messages of 10 KiB compressed with `lz4`, `acks=1` and no key.

**Flat out**, one worker and a source without limit:

| Setting | 1 topic | 10 topics | 25 topics |
| --- | --- | --- | --- |
| by default | | 4,700 messages a second, 1 a batch | |
| `batch_size` at 131072 | 6,100, 10 a batch | 6,100, 4.7 a batch | 6,600, 2.7 a batch |
| and `linger_ms` at 20, **alone** | 3,400, 10.8 a batch | 3,100, 6.8 a batch | |
| and `linger_ms` at 20 with `pipeline.batch.size` at 500 | 6,400, 11.2 a batch | 6,300, 8.4 a batch | 6,300, 7.1 a batch |
| and `pipeline.batch.size` at 500, without `linger_ms` | | 7,100, 6.7 a batch | 7,900, 5.1 a batch |

Even with this packet, `linger_ms` thus costs 11 to 20% of the throughput of a worker, for fuller batches. If Logstash is what
struggles, try the packet without it first.

With a random key, 10 topics of 6 partitions: 5,700 messages a second and 1.6 a batch with `batch_size`, then 6,200 and 5.9 a batch
with the two other settings.

**At a low rate**, 25 topics, 250 messages a second in all and four workers:

| Setting | Messages a batch | Wait of a message in Logstash |
| --- | --- | --- |
| `batch_size` at 131072 | 2.9 | 1 s on average, 2 s at most |
| and `linger_ms` at 20 with `pipeline.batch.size` at 250 | 6.2 | 2 s, 4 s at most |
| and `linger_ms` at 20 with `pipeline.batch.size` at 500 | 7.5 | 4 s, 8 s at most |

With a key, a topic of 48 partitions at 300 messages a second goes from 2 messages a batch to 6.2 with the two other settings, and
the wait from 0.8 to 3.3 s on average. At 10 messages a second, the packet no longer fills: 4 messages a batch with 125 as with
500.

A single topic without a key needs only `batch_size`, even at 60 messages a second on 48 partitions: 8 messages a batch instead of
one.

## See also

- [Topics](topics.md)
- [Slow writes](../physical/slow-writes.md)
