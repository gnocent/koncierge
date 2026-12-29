# Thresholds catalogue

This page answers: which metrics can a threshold use, and how do I combine or compare them?

## Thresholds catalogue

A rule names `<scope>.<metric>`. The scope tells which objects it judges. Each line below is one metric, with its unit.

### `broker.` (the brokers, by id; need the agents of [broker-host-metrics](broker-host-metrics.md))

- `bytes_in`, `bytes_out`, `bytes_rejected`: bytes/s received, sent, rejected; `messages_in`: messages/s.
- `produce_failed`, `fetch_failed`: failed requests/s; `produce_requests`, `fetch_requests`: all requests/s.
- `produce_failed_ratio`, `fetch_failed_ratio`: share of failed requests, worked out (nothing under one request a second).
- `isr_shrinks`, `isr_expands`: events/s; `leader_elections`, `unclean_leader_elections`: elections/s.
- `request_handler_idle`, `network_idle`: idle share of the threads, 0 saturated, 1 idle.
- `process_cpu`: CPU of the JVM over the processors the broker may use (its quota or its cpuset, else the whole machine), ratio 0 to 1; `request_queue_size`: requests waiting.
- `under_replicated_partitions`, `offline_partitions`: partitions.
- `active_controller`: 0 or 1.
- `produce_p99_ms`, `fetch_consumer_p99_ms`, `fetch_follower_p99_ms`: 99th percentile, ms.
- `produce_mean_ms`, `fetch_consumer_mean_ms`, `fetch_follower_mean_ms`: mean over the interval, ms.
- `produce_queue_ms`, `produce_local_ms`, `produce_remote_ms`, `produce_response_queue_ms`, `produce_send_ms`, `produce_throttle_ms`: mean over the interval of each step of the produce requests (queue, leader, followers, response queue, sending, throttle), ms.
- `heap_used_bytes`: bytes.
- `open_fds`, `max_fds`: file descriptors; `fd_used_ratio`: worked out.
- `restarts_24h`: times it came back in 24 hours, read in the metadata log (no series: no `vs`).
- `slow_write_ms`: ms a write lasts on the broker that makes the others wait, 0 for one that makes none wait; judged against the habit of the brokers (no series: no `vs`, no replay). The shipped rule `slow_writes` rests on it (over 20); `writes_throttled` reads `produce_throttle_ms` (over 100) and `network_threads_saturated` reads `network_idle` (under 0.2): [Slow writes](../4-use/physical/slow-writes.md).

### `host.` (the machines; `<host>:<mount point>` or `<host>:<device>` for the finer ones)

- `cpu_busy`, `memory_used_ratio`: ratios.
- `fs_used_ratio`: ratio, by mount point.
- `net_receive_bytes`, `net_transmit_bytes`: bytes/s, sum of the interfaces but `lo` (no series: no `vs`).
- `disk_read_bytes`, `disk_written_bytes`: bytes/s, by device.

### `group.` (the consumer groups)
- `lag_seconds`: how far behind in time.
- `lag_messages`: messages left to read, over its topics.

### `topic.` (the topics)
- `produced`: messages/s.
- `bytes`: size on disk, all replicas.
- `fill_ratio`: biggest partition over `retention.bytes` (no series: no `vs`).

## Several conditions (`and`)

Add up to two conditions to a rule; all must hold, for the whole `for`. Each has `metric`, `op` and `value`, on the same kind of object (brokers with brokers, a host with host metrics). Only "and" exists. An object with a gap on one condition does not cross.

```yaml
alerts:
  rules:
    - name: saturated-host
      metric: host.cpu_busy
      op: ">"
      value: 0.9
      for: 10m
      and:
        - {metric: host.memory_used_ratio, op: ">=", value: 0.85}
```

## Relative rules (`vs`, `floor`)

`vs: 1h` or `vs: 1d` compares with the same quantity earlier. `value` is then a variation in percent (`-50`: a drop of more than 50 %). `floor`, in the unit of the metric, sets the rule aside while the reference is lower.

```yaml
alerts:
  rules:
    - {name: production-drop, metric: topic.produced, vs: 1d, op: "<", value: -50, floor: 10, for: 10m}
```

- Judged on 5-minute slots, so a relative rule is 5 to 10 minutes behind an absolute one.
- A missing reference, or one under `floor`, is never a crossing. A slot with no measure is never filled in.

## "Would have rung N times"

Each rule is replayed on the history kept (5-minute series, 15 days by default) and shown in the Rules section of the Alerts screen: state now, episodes, and one bar per day. It is approximate (5-minute steps, silences and restarts ignored), computed in the background, and limited to the 500 objects nearest to the threshold. A rule with a `for` under 5 minutes is replayed at 5. `GET /api/v1/clusters/{id}/rules` gives the same.

## See also

- [Alerts and thresholds](alerts-and-thresholds.md)
- [Broker and host metrics](broker-host-metrics.md)
- [Journal alerts](journal-alerts.md)
