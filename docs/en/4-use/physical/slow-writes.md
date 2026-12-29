# Slow writes: is it Kafka?

A producer (Logstash, an application, a connector) writes slowly. This page tells how to know whether Kafka slows it down, and
what to change.

[![Video: eight brokers wait for the copies of broker 5](../../../assets/writes-video.jpg)](https://github.com/gnocent/koncierge/releases/download/v0.61.0/koncierge-slow-writes-en.mp4)

*On video (1 min 47, no sound, a download): an alert, the broker eight others wait for, its disk, then the batches of Logstash.*

## The path

1. **[Alerts](../operations/alerts.md)**: "broker 5 makes 8 brokers wait". **Physical view**, in the right column, leads to the
   map. No alert: start at step 2.
2. **[Racks and brokers](overview.md)**, see **Write**: the banner answers. "Kafka is not slowing anything": look at the producer
   and its batches (step 5). Otherwise it names the broker at fault when the measures point to one, and the right column says
   what to do. **Drawing** ties each waiting broker to the one it waits for; **Time** shows the hour when everything slowed down.
3. **[Health of a broker](zoom.md)**, choice **Write**: the path of a write and the duration of each step, then three bands over
   time (write, threads, batches). Open a broker that waits first, then the one it waits for.
4. **[A topic](../data/topic.md)**: while a broker slows writes, its right column says how many of its partitions it touches.
5. **[Topics](../data/topics.md)** by **Batches**: the topics whose messages leave in packets that are too small, and the
   setting to copy ([Small batches](../data/small-batches.md), with Logstash).

## Where the time goes

Kafka times each write by steps. The longest one says where to look.

| Longest step | What it says | What to change |
| --- | --- | --- |
| **Queue** | the threads that handle requests cannot keep up | threads busy and CPU free: `num.io.threads`, doubled at most; CPU full, its own or its machine's: lighten it; threads free: the CPU of its machine, then its pauses (GC) |
| **Leader** | the broker is slow to write locally | its disk, and the brokers of the same machine |
| **Copies** | it waits for its followers (producers in `acks=all`) | the broker named; if none stands out, `num.replica.fetchers` to 2, then 4; a broker that waits far longer than the others: its network card |
| **Response** | the response leaves badly | network threads busy: `num.network.threads`, doubled at most; threads free: the CPU of its machine, then its pauses (GC) |
| None, but the producer is throttled | a quota imposes a wait after the response | raise the limit, or smooth the sending |

Koncierge gives the command to copy; it does not run it.

With `acks=1`, the default of Logstash, the producer does not wait for the copies: a slow follower does not slow it down, look at
the Leader step instead. Koncierge never advises switching to `acks=1`: messages are lost if a leader falls.

Measured on three brokers. A neighbor that takes the CPU of the machine brings a write from under 1 ms to 33 ms, 20 of them at the
Response step, while the broker shows only 2 % of CPU. A saturated network card shows at the Copies step (68 ms), hardly at the
Response step (0.2 ms): Kafka takes a response as sent as soon as it has handed it to the system.

## When a write is said to be slow

Over 20 ms **and** at least three times the broker's habit at this hour, for 5 minutes. The habit needs 7 days of measures:
before that, the durations are shown, with no verdict and no alert. A broker that has always been slow raises no alert, but
the screen still names its longest step. Under one batch a second, or ten writes a minute, nothing is judged, unless a write is
under way at least half of the time: a broker that is almost blocked finishes few of them. The 20 ms limit is the one of the
rule `slow_writes` ([alerts and thresholds](../../3-configure/alerts-and-thresholds.md)).

## What Koncierge does not see

- The time spent at the producer (filters, internal queue) and on the network up to the broker: Kafka's stopwatch starts when
  the request has arrived.
- One producer in particular: the measures are per broker and per topic. The mean of a broker mixes its producers in
  `acks=all`, which wait for the copies, and those in `acks=1`, which do not.
- The share of the commits: Kafka counts each commit of a consumer group as a batch of one message. On a broker that is little
  written to, “messages per batch” drops accordingly. Topics by **Batches**, read topic by topic, does not have this bias.

## What you need

An agent on each broker ([broker metrics](../../3-configure/broker-host-metrics.md)): Jolokia, or the jmx_exporter with the
[rules file](../../../../bench/collect/jmx-exporter-kafka.yml) of this version, which carries the steps. Without an agent, the axis is greyed out. For batches, Jolokia is enough;
with the jmx_exporter, uncomment the per-topic lines of the same file. Without a machine agent, Koncierge does not see that a neighbor takes the
CPU: it says so, and advises looking at it before adding threads.

## See also

- [Racks and brokers](overview.md)
- [Small batches: setting Logstash](../data/small-batches.md)
- [Alerts](../operations/alerts.md)
